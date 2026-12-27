package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/docker/go-units"
	"github.com/xmdhs/banxunlei/internal/btn"
	"github.com/xmdhs/banxunlei/internal/rules"
	"github.com/xmdhs/banxunlei/internal/store"
	"github.com/xmdhs/banxunlei/qbittorrent"
	"golang.org/x/sync/errgroup"
)

type Options struct {
	DownloaderID        string
	BanDuration         time.Duration
	ExternalBanListURL  string
	UseJavaDefaults     bool
	EnableBuiltinRules  bool
	AutoRangeBan        rules.AutoRangeBanConfig
	AntiVampire         rules.AntiVampireConfig
	MultiDialing        rules.MultiDialingConfig
	IdleConnection      rules.IdleConnectionConfig
	PeerIDBlacklist     []string
	ClientNameBlacklist []string
	PCB                 rules.PCBConfig
}

type Engine struct {
	store     *store.Store
	btn       *btn.Client
	pcb       *rules.ProgressCheatBlocker
	multiDial *rules.MultiDialingBlocker
	idleProt  *rules.IdleConnectionProtector

	mu                sync.RWMutex
	opts              Options
	peerIDRules       []*rules.StringRule
	clientNameRules   []*rules.StringRule
	syncMu            sync.Mutex
	syncedQbit        *qbittorrent.Qbit
	syncedIPs         []string
	externalIPList    atomic.Pointer[rules.IPList]
	lastScanAt        atomic.Int64
	lastScanErr       atomic.Value
	externalRuleCount atomic.Int64
	activeSnapshot    atomic.Pointer[ActiveSnapshot]
}

func New(ctx context.Context, st *store.Store, btnClient *btn.Client, opts Options) (*Engine, error) {
	e := &Engine{
		store:     st,
		btn:       btnClient,
		pcb:       rules.NewProgressCheatBlocker(opts.PCB, st),
		multiDial: rules.NewMultiDialingBlocker(opts.MultiDialing),
		idleProt:  rules.NewIdleConnectionProtector(opts.IdleConnection),
	}
	e.externalIPList.Store(rules.NewEmptyIPList())
	apply, err := e.PrepareOptions(opts)
	if err != nil {
		return nil, err
	}
	apply()
	if st == nil {
		return nil, fmt.Errorf("封禁引擎需要 SQLite 存储")
	}
	return e, nil
}

func (e *Engine) SetBTNClient(b *btn.Client) {
	e.mu.Lock()
	e.btn = b
	e.mu.Unlock()
}

func (e *Engine) PrepareOptions(opts Options) (func(), error) {
	var peerRules, clientRules []*rules.StringRule
	if opts.UseJavaDefaults {
		peerRules = append(peerRules, rules.ParseStringRules(rules.DefaultJavaPeerIDRules)...)
		clientRules = append(clientRules, rules.ParseStringRules(rules.DefaultJavaClientNameRules)...)
	}
	customPeer, err := rules.ParseStringRulesStrict(opts.PeerIDBlacklist)
	if err != nil {
		return nil, fmt.Errorf("parse PeerIDBlacklist: %w", err)
	}
	customClient, err := rules.ParseStringRulesStrict(opts.ClientNameBlacklist)
	if err != nil {
		return nil, fmt.Errorf("parse ClientNameBlacklist: %w", err)
	}
	peerRules = append(peerRules, customPeer...)
	clientRules = append(clientRules, customClient...)

	opts.AutoRangeBan.FillDefaults()
	opts.AntiVampire.FillDefaults()
	opts.MultiDialing.FillDefaults()
	opts.IdleConnection.FillDefaults()
	opts.PCB.FillDefaults()

	return func() {
		e.mu.Lock()
		if e.opts.ExternalBanListURL != opts.ExternalBanListURL {
			e.externalIPList.Store(rules.NewEmptyIPList())
			e.externalRuleCount.Store(0)
		}
		e.opts = opts
		e.peerIDRules = peerRules
		e.clientNameRules = clientRules
		e.mu.Unlock()
		e.pcb.UpdateConfig(opts.PCB)
		e.multiDial.UpdateConfig(opts.MultiDialing)
		e.idleProt.UpdateConfig(opts.IdleConnection)
	}, nil
}

func (e *Engine) UpdateExternalList(ctx context.Context, httpClient *http.Client) (int, error) {
	e.mu.RLock()
	targetURL := strings.TrimSpace(e.opts.ExternalBanListURL)
	e.mu.RUnlock()
	if targetURL == "" {
		e.externalIPList.Store(rules.NewEmptyIPList())
		e.externalRuleCount.Store(0)
		return 0, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return 0, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("external ban list HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
	if err != nil {
		return 0, err
	}
	list := rules.ParseIPList(string(body))
	e.mu.RLock()
	defer e.mu.RUnlock()
	if targetURL != strings.TrimSpace(e.opts.ExternalBanListURL) {
		return 0, fmt.Errorf("外部列表地址已改变")
	}
	e.externalIPList.Store(list)
	e.externalRuleCount.Store(int64(list.Size()))
	return list.Size(), nil
}

func (e *Engine) ExternalRuleCount() int64 {
	return e.externalRuleCount.Load()
}

func (e *Engine) LastScanInfo() (int64, string) {
	errStr, _ := e.lastScanErr.Load().(string)
	return e.lastScanAt.Load(), errStr
}

func (e *Engine) CleanupPCB(ctx context.Context) {
	if deleted, err := e.pcb.CleanupExpired(ctx); err == nil && deleted > 0 {
		log.Printf("[PCB] cleaned up %d expired records", deleted)
	}
	e.multiDial.Cleanup(time.Now())
}

func (e *Engine) CleanupSwarm(ctx context.Context) {
	if e.store == nil {
		return
	}
	cutoff := time.Now().Add(-7 * 24 * time.Hour).UnixMilli()
	if deleted, err := e.store.CleanupSwarmBefore(ctx, cutoff); err == nil && deleted > 0 {
		log.Printf("[Swarm] cleaned up %d expired records", deleted)
	}
}

func (e *Engine) CleanupBanHistory(ctx context.Context, retentionDays int, btnSubmitEnabled bool) {
	if e.store == nil || retentionDays <= 0 {
		return
	}
	now := time.Now()
	cutoff := now.Add(-time.Duration(retentionDays) * 24 * time.Hour).UnixMilli()
	maxReportedID := int64(-1)
	if btnSubmitEnabled {
		maxReportedID = 0
		if v, ok, err := e.store.GetMeta(ctx, "btn.submit_bans.cursor"); err == nil && ok {
			if parsed, err := strconv.ParseInt(v, 10, 64); err == nil {
				maxReportedID = parsed
			}
		}
	}
	if deleted, err := e.store.CleanupBanHistoryBefore(ctx, cutoff, now.UnixMilli(), maxReportedID); err == nil && deleted > 0 {
		log.Printf("[BanHistory] cleaned up %d expired records (retention=%dd)", deleted, retentionDays)
	}
	e.store.IncrementalVacuum(ctx)
}

// 全量同步、手动解封和扫描按顺序执行，避免较旧的快照覆盖较新的结果。
func (e *Engine) UnbanIP(ctx context.Context, q *qbittorrent.Qbit, ip string) error {
	e.syncMu.Lock()
	defer e.syncMu.Unlock()
	trimmed := strings.TrimSpace(ip)
	if _, err := e.store.MarkUnbannedByIP(ctx, trimmed); err != nil {
		return err
	}
	e.multiDial.ForgetIP(trimmed)
	_, err := e.syncBans(ctx, q, nil)
	return err
}

func (e *Engine) UnbanByAllowList(ctx context.Context, q *qbittorrent.Qbit, allowList *rules.IPList) {
	if allowList == nil || allowList.Size() == 0 {
		return
	}
	e.syncMu.Lock()
	defer e.syncMu.Unlock()
	if _, err := e.syncBans(ctx, q, allowList); err != nil {
		log.Printf("[BTN] 同步白名单解封失败: %v", err)
	}
}

func (e *Engine) syncBans(ctx context.Context, q *qbittorrent.Qbit, allowList *rules.IPList) ([]store.ActiveBan, error) {
	bans, err := e.store.ActiveBans(ctx, time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	e.mu.RLock()
	b := e.btn
	e.mu.RUnlock()
	active := bans[:0]
	ips := make([]string, 0, len(bans))
	portByIP := make(map[string]int, len(bans))
	for _, ban := range bans {
		_, allowed := allowList.Match(ban.IP)
		if allowList == nil && b != nil {
			_, allowed = b.MatchAllow(ban.IP)
		}
		if allowed {
			if _, err = e.store.MarkUnbannedByIP(ctx, ban.IP); err != nil {
				return nil, err
			}
			continue
		}
		active = append(active, ban)
		ips = append(ips, ban.IP)
		portByIP[ban.IP] = ban.Port
	}
	slices.Sort(ips)
	if q == nil || (q == e.syncedQbit && slices.Equal(ips, e.syncedIPs)) {
		return active, nil
	}
	// 已与当前 qBittorrent 对齐且仅有新增 IP 时，优先使用 /api/v2/transfer/banPeers 增量追加。
	if q == e.syncedQbit {
		if added, ok := addedOnlyDiff(e.syncedIPs, ips); ok && len(added) > 0 {
			targets := make([]qbittorrent.BanPeerTarget, 0, len(added))
			for _, ip := range added {
				targets = append(targets, qbittorrent.BanPeerTarget{
					IP:   ip,
					Port: portByIP[ip],
				})
			}
			if err = q.BanPeers(ctx, targets); err != nil {
				e.syncedQbit = nil
				return nil, err
			}
			e.syncedIPs = ips
			return active, nil
		}
	}
	// 首次启动、重连，或存在过期/手动解封时，全量覆盖 qBittorrent 的 banned_IPs。
	e.syncedQbit = nil
	if err = q.BanIps(ctx, ips); err != nil {
		return nil, err
	}
	e.syncedQbit = q
	e.syncedIPs = ips
	return active, nil
}

// addedOnlyDiff returns the elements present in nextSorted but not in prevSorted
// if and only if every element in prevSorted is still present in nextSorted.
func addedOnlyDiff(prevSorted, nextSorted []string) ([]string, bool) {
	var added []string
	i, j := 0, 0
	for i < len(prevSorted) && j < len(nextSorted) {
		if prevSorted[i] == nextSorted[j] {
			i++
			j++
		} else if prevSorted[i] > nextSorted[j] {
			added = append(added, nextSorted[j])
			j++
		} else {
			return nil, false
		}
	}
	if i < len(prevSorted) {
		return nil, false
	}
	for j < len(nextSorted) {
		added = append(added, nextSorted[j])
		j++
	}
	return added, true
}

type banDecision struct {
	banDurationMs  int64
	rangeExpiry    int64
	reportable     bool
	module         string
	rule           string
	description    string
	structuredData string
}

func (e *Engine) Scan(ctx context.Context, q *qbittorrent.Qbit) (scanErr error) {
	e.syncMu.Lock()
	defer e.syncMu.Unlock()
	defer func() {
		if scanErr != nil {
			e.lastScanErr.Store(scanErr.Error())
		}
	}()
	active, err := e.syncBans(ctx, q, nil)
	if err != nil {
		return err
	}
	now := time.Now()
	nowMs := now.UnixMilli()

	torrents, err := q.GetActiveTorrents(ctx)
	if err != nil {
		e.lastScanErr.Store(err.Error())
		return err
	}

	e.mu.RLock()
	opts := e.opts
	btnClient := e.btn
	peerIDRules := e.peerIDRules
	clientNameRules := e.clientNameRules
	e.mu.RUnlock()
	rangeSnapshot := make(map[netip.Prefix]int64)
	if opts.AutoRangeBan.Enabled {
		for _, ban := range active {
			if ban.DirectUntil <= nowMs {
				continue
			}
			if pfx, err := opts.AutoRangeBan.PrefixForIP(ban.IP); err == nil {
				rangeSnapshot[pfx] = max(rangeSnapshot[pfx], ban.DirectUntil)
			}
		}
	}

	extIPList := e.externalIPList.Load()
	banDuration := opts.BanDuration
	if banDuration <= 0 {
		banDuration = 12 * time.Hour
	}
	expireAtMs := now.Add(banDuration).UnixMilli()

	activeIPSet := make(map[string]struct{}, len(active))
	for _, b := range active {
		activeIPSet[b.IP] = struct{}{}
	}
	var (
		addedMu              sync.Mutex
		newBans              []store.BanRecord
		stillConnectedBanned = make(map[string]struct{})
		seenIdleKeys         = make(map[string]struct{})
		pcbBatch             []store.PCBState
		swarmBatch           []store.SwarmObservation
		torrentSnaps         = make([]ActiveTorrentSnapshot, 0, len(torrents))
		totalActivePeer      int
	)

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(5)

	for _, t := range torrents {
		t := t
		g.Go(func() error {
			peers, err := q.GetPeers(gctx, t.Hash)
			if err != nil {
				return err
			}
			isPriv, _ := q.ResolveIsPrivate(gctx, t)
			if len(peers) == 0 {
				addedMu.Lock()
				torrentSnaps = append(torrentSnaps, ActiveTorrentSnapshot{
					Hash:      t.Hash,
					Name:      t.Name,
					Size:      t.EffectiveSize(),
					Progress:  t.Progress,
					UpSpeed:   t.UpSpeed,
					IsPrivate: isPriv,
					Peers:     []ActivePeerSnapshot{},
				})
				addedMu.Unlock()
				return nil
			}
			pcb, err := e.pcb.ForTorrent(gctx, t, peers)
			if err != nil {
				return err
			}
			torrentID := btn.TorrentIdentifier(t.Hash)
			torrentSize := t.EffectiveSize()
			downloaderID := opts.DownloaderID
			if downloaderID == "" {
				downloaderID = "qBittorrent"
			}
			var localSwarm []store.SwarmObservation
			peerSnaps := make([]ActivePeerSnapshot, 0, len(peers))
			for _, p := range peers {
				_, alreadyBanned := activeIPSet[p.IP]
				if isAcceptableSwarmPeer(p) {
					localSwarm = append(localSwarm, store.SwarmObservation{
						TorrentIdentifier:  torrentID,
						TorrentIsPrivate:   isPriv,
						TorrentSize:        torrentSize,
						Downloader:         downloaderID,
						DownloaderProgress: t.Progress,
						PeerIP:             p.IP,
						PeerPort:           p.Port,
						PeerID:             p.PeerIdClient,
						PeerClientName:     p.Client,
						PeerProgress:       p.Progress,
						PeerLastFlags:      p.Flags,
						Uploaded:           p.Uploaded,
						Downloaded:         p.Downloaded,
						ObservedAt:         nowMs,
					})
				}
				if alreadyBanned {
					peerSnaps = append(peerSnaps, ActivePeerSnapshot{
						IP:         p.IP,
						Port:       p.Port,
						Client:     p.Client,
						PeerID:     p.PeerIdClient,
						Progress:   p.Progress,
						Flags:      p.Flags,
						Uploaded:   p.Uploaded,
						Downloaded: p.Downloaded,
						Banned:     true,
					})
					addedMu.Lock()
					stillConnectedBanned[p.IP] = struct{}{}
					addedMu.Unlock()
					continue
				}
				if opts.IdleConnection.Enabled {
					addedMu.Lock()
					seenIdleKeys[rules.IdleEntryKey(t.Hash, p)] = struct{}{}
					addedMu.Unlock()
				}
				dec, shouldBan := e.evaluatePeer(gctx, pcb, torrentID, t, p, now, opts, btnClient, peerIDRules, clientNameRules, extIPList, rangeSnapshot)
				peerSnaps = append(peerSnaps, ActivePeerSnapshot{
					IP:         p.IP,
					Port:       p.Port,
					Client:     p.Client,
					PeerID:     p.PeerIdClient,
					Progress:   p.Progress,
					Flags:      p.Flags,
					Uploaded:   p.Uploaded,
					Downloaded: p.Downloaded,
					Banned:     shouldBan,
				})
				if !shouldBan {
					continue
				}
				until := expireAtMs
				if dec.banDurationMs > 0 {
					until = now.Add(time.Duration(dec.banDurationMs) * time.Millisecond).UnixMilli()
				}
				if dec.rangeExpiry > 0 {
					until = min(until, dec.rangeExpiry)
				}
				rec := store.BanRecord{
					BanAt:              nowMs,
					ExpireAt:           until,
					Unbanned:           false,
					Reportable:         dec.reportable,
					PeerIP:             p.IP,
					PeerPort:           p.Port,
					PeerID:             p.PeerIdClient,
					PeerClientName:     p.Client,
					PeerProgress:       p.Progress,
					PeerFlag:           p.Flags,
					FromPeerTraffic:    p.Downloaded,
					ToPeerTraffic:      p.Uploaded,
					TorrentHash:        t.Hash,
					TorrentName:        t.Name,
					TorrentIdentifier:  torrentID,
					TorrentIsPrivate:   isPriv,
					TorrentSize:        t.EffectiveSize(),
					DownloaderProgress: t.Progress,
					Module:             dec.module,
					Rule:               dec.rule,
					Description:        dec.description,
					StructuredData:     dec.structuredData,
				}
				addedMu.Lock()
				newBans = append(newBans, rec)
				addedMu.Unlock()
			}
			addedMu.Lock()
			swarmBatch = append(swarmBatch, localSwarm...)
			for _, st := range pcb.PendingStates() {
				pcbBatch = append(pcbBatch, st)
			}
			totalActivePeer += len(peerSnaps)
			torrentSnaps = append(torrentSnaps, ActiveTorrentSnapshot{
				Hash:      t.Hash,
				Name:      t.Name,
				Size:      torrentSize,
				Progress:  t.Progress,
				UpSpeed:   t.UpSpeed,
				IsPrivate: isPriv,
				PeerCount: len(peerSnaps),
				Peers:     peerSnaps,
			})
			addedMu.Unlock()
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		e.lastScanErr.Store(err.Error())
		return err
	}
	e.idleProt.SweepUnseen(seenIdleKeys)

	if err := e.store.UpsertPCBStates(ctx, pcbBatch); err != nil {
		return fmt.Errorf("写入 PCB 状态: %w", err)
	}
	seenNewIP := make(map[string]struct{}, len(newBans))
	insertedBans := 0
	for _, rec := range newBans {
		if _, dup := seenNewIP[rec.PeerIP]; dup {
			continue
		}
		seenNewIP[rec.PeerIP] = struct{}{}
		if _, err := e.store.InsertBan(ctx, rec); err != nil {
			return fmt.Errorf("写入封禁记录: %w", err)
		}
		insertedBans++
		log.Printf("BAN ip=%s port=%d peerID=%q client=%q torrent=%q module=%s rule=%s uploaded=%s progress=%.2f%%",
			rec.PeerIP, rec.PeerPort, rec.PeerID, rec.PeerClientName, rec.TorrentName, rec.Module, rec.Rule, units.HumanSize(float64(rec.ToPeerTraffic)), rec.PeerProgress*100)
	}
	if len(stillConnectedBanned) > 0 {
		log.Printf("[qBittorrent] 检测到 %d 个已封禁 IP 仍处于连接状态，触发全量同步 banned_IPs", len(stillConnectedBanned))
		e.syncedQbit = nil
	}
	if insertedBans > 0 || len(stillConnectedBanned) > 0 {
		if _, err := e.syncBans(ctx, q, nil); err != nil {
			return err
		}
	}
	if err := e.store.UpsertSwarmObservations(ctx, swarmBatch); err != nil {
		return fmt.Errorf("写入 Swarm 状态: %w", err)
	}

	sortActiveTorrents(torrentSnaps)
	e.activeSnapshot.Store(&ActiveSnapshot{
		UpdatedAt:     nowMs,
		TotalTorrents: len(torrentSnaps),
		TotalPeers:    totalActivePeer,
		Torrents:      torrentSnaps,
	})
	e.lastScanAt.Store(nowMs)
	e.lastScanErr.Store("")
	return nil
}

func (e *Engine) evaluatePeer(
	ctx context.Context,
	pcb *rules.ProgressCheatBlocker,
	torrentID string,
	t qbittorrent.TorrentsInfo,
	p qbittorrent.Peer,
	now time.Time,
	opts Options,
	btnClient *btn.Client,
	peerIDRules, clientNameRules []*rules.StringRule,
	extIPList *rules.IPList,
	rangeSnapshot map[netip.Prefix]int64,
) (banDecision, bool) {
	// 1. BTN Strong AllowList (highest priority: force skip)
	if btnClient != nil {
		if _, ok := btnClient.MatchAllow(p.IP); ok {
			return banDecision{}, false
		}
	}

	// 2. BTN PermissiveList (exempts IP-based rules, still checks behavior/identity rules)
	permissive := false
	if btnClient != nil {
		_, permissive = btnClient.MatchPermissive(p.IP)
	}

	// 3. PeerID / ClientName Blacklist (aligned with Java defaults + custom rules)
	if act, r := rules.MatchRuleList(peerIDRules, p.PeerIdClient); act == rules.ActionBan {
		return banDecision{
			reportable:     true,
			module:         "banxunlei.peer-id-blacklist",
			rule:           r.Method + ":" + r.Content,
			description:    "Matched PeerID blacklist: " + r.Content,
			structuredData: marshalSD(map[string]any{"peerId": p.PeerIdClient, "rule": r.Raw}),
		}, true
	}
	if act, r := rules.MatchRuleList(clientNameRules, p.Client); act == rules.ActionBan {
		return banDecision{
			reportable:     true,
			module:         "banxunlei.client-name-blacklist",
			rule:           r.Method + ":" + r.Content,
			description:    "Matched ClientName blacklist: " + r.Content,
			structuredData: marshalSD(map[string]any{"clientName": p.Client, "rule": r.Raw}),
		}, true
	}

	// 4. Native Go equivalents of PeerBanHelper's 4 built-in Aviator scripts
	if opts.EnableBuiltinRules {
		if hit, ok := rules.CheckBuiltinScripts(p); ok {
			return banDecision{
				reportable:     true,
				module:         "banxunlei.builtin-script",
				rule:           hit.Rule,
				description:    hit.Description,
				structuredData: marshalSD(map[string]any{"script": hit.Rule, "peerId": p.PeerIdClient, "clientName": p.Client}),
			}, true
		}
	}

	// 5. AntiVampire (aligned with Java PBH Xunlei preset)
	if avRes := rules.CheckAntiVampire(opts.AntiVampire, t, p); avRes.Ban {
		return banDecision{
			banDurationMs:  avRes.BanDurationMs,
			reportable:     true,
			module:         "banxunlei.anti-vampire",
			rule:           avRes.Rule,
			description:    avRes.Description,
			structuredData: avRes.StructuredData,
		}, true
	}

	// 6. Progress Cheat Blocker (aligned with Java PCB)
	if pcbRes := pcb.Check(ctx, t, p, now); pcbRes.Ban {
		return banDecision{
			banDurationMs:  pcbRes.BanDurationMs,
			reportable:     pcbRes.Reportable,
			module:         "banxunlei.progress-cheat-blocker",
			rule:           pcbRes.Rule,
			description:    pcbRes.Description,
			structuredData: pcbRes.StructuredData,
		}, true
	}

	// 7. Idle Connection DoS Protection (aligned with Java PBH)
	if idleRes := e.idleProt.Check(t, p, now); idleRes.Ban {
		return banDecision{
			banDurationMs:  idleRes.BanDurationMs,
			reportable:     true,
			module:         "banxunlei.idle-connection-dos-protection",
			rule:           idleRes.Rule,
			description:    idleRes.Description,
			structuredData: idleRes.StructuredData,
		}, true
	}

	// 8. BTN rule_peer_identity (aligned with Java PBH / Sparkle3: server handles downstream filtering)
	if btnClient != nil {
		if ruleName, desc, ok := btnClient.MatchPeerIdentity(p.PeerIdClient, p.Client, p.IP, p.Port); ok {
			return banDecision{
				reportable:     true,
				module:         "banxunlei.btn-peer-identity",
				rule:           ruleName,
				description:    desc,
				structuredData: marshalSD(map[string]any{"rule": ruleName}),
			}, true
		}
	}

	// 9. IP-based rules (skipped if matched BTN permissive list)
	if !permissive {
		if btnClient != nil {
			if comment, ok := btnClient.MatchDeny(p.IP); ok {
				return banDecision{
					reportable:     true,
					module:         "banxunlei.btn-ip-denylist",
					rule:           "btn-ip-denylist",
					description:    "Matched BTN IP DenyList: " + comment,
					structuredData: marshalSD(map[string]any{"comment": comment}),
				}, true
			}
		}
		if comment, ok := extIPList.Match(p.IP); ok {
			return banDecision{
				reportable:     true,
				module:         "banxunlei.external-ip-list",
				rule:           "external-ip-list",
				description:    "Matched external IP ban list: " + comment,
				structuredData: marshalSD(map[string]any{"comment": comment}),
			}, true
		}
		if mdRes := e.multiDial.Check(torrentID, p, now); mdRes.Ban {
			return banDecision{
				banDurationMs:  mdRes.BanDurationMs,
				reportable:     true,
				module:         "banxunlei.multi-dialing-blocker",
				rule:           mdRes.Rule,
				description:    mdRes.Description,
				structuredData: mdRes.StructuredData,
			}, true
		}
		if opts.AutoRangeBan.Enabled {
			if pfx, err := opts.AutoRangeBan.PrefixForIP(p.IP); err == nil {
				if until := rangeSnapshot[pfx]; until > now.UnixMilli() {
					return banDecision{
						banDurationMs:  opts.AutoRangeBan.BanDurationMs,
						reportable:     true,
						module:         "banxunlei.auto-range-ban",
						rangeExpiry:    until,
						rule:           pfx.String(),
						description:    "Matched auto-range ban prefix: " + pfx.String(),
						structuredData: marshalSD(map[string]any{"prefix": pfx.String()}),
					}, true
				}
			}
		}
	}

	return banDecision{}, false
}

// isAcceptableSwarmPeer mirrors Sparkle3's PingSwarmController.isAcceptableSwarm check.
func isAcceptableSwarmPeer(p qbittorrent.Peer) bool {
	if strings.TrimSpace(p.IP) == "" {
		return false
	}
	if strings.TrimSpace(p.PeerIdClient) != "" || strings.TrimSpace(p.Client) != "" {
		return true
	}
	if p.Uploaded > 0 || p.Downloaded > 0 || p.Progress > 0 {
		return true
	}
	return false
}

func marshalSD(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

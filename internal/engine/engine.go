package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"regexp"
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
	BanPeerIdReg        string
	BanClientReg        string
	ExternalBanListURL  string
	UseJavaDefaults     bool
	EnableBuiltinRules  bool
	AutoRangeBan        bool
	PeerIDBlacklist     []string
	ClientNameBlacklist []string
	PCB                 rules.PCBConfig
}

type Engine struct {
	store *store.Store
	btn   *btn.Client
	pcb   *rules.ProgressCheatBlocker

	mu                sync.RWMutex
	opts              Options
	banPeerIdReg      *regexp.Regexp
	banClientReg      *regexp.Regexp
	peerIDRules       []*rules.StringRule
	clientNameRules   []*rules.StringRule
	syncMu            sync.Mutex
	syncedQbit        *qbittorrent.Qbit
	syncedIPs         []string
	externalIPList    atomic.Pointer[rules.IPList]
	lastScanAt        atomic.Int64
	lastScanErr       atomic.Value
	externalRuleCount atomic.Int64
}

func New(ctx context.Context, st *store.Store, btnClient *btn.Client, opts Options) (*Engine, error) {
	e := &Engine{
		store: st,
		btn:   btnClient,
		pcb:   rules.NewProgressCheatBlocker(opts.PCB, st),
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
	var peerRe, clientRe *regexp.Regexp
	var err error
	if strings.TrimSpace(opts.BanPeerIdReg) != "" {
		if peerRe, err = regexp.Compile(opts.BanPeerIdReg); err != nil {
			return nil, fmt.Errorf("compile BanPeerIdReg: %w", err)
		}
	}
	if strings.TrimSpace(opts.BanClientReg) != "" {
		if clientRe, err = regexp.Compile(opts.BanClientReg); err != nil {
			return nil, fmt.Errorf("compile BanClientReg: %w", err)
		}
	}

	var peerIDRaw, clientRaw []string
	if opts.UseJavaDefaults {
		peerIDRaw = append(peerIDRaw, rules.DefaultJavaPeerIDRules...)
		clientRaw = append(clientRaw, rules.DefaultJavaClientNameRules...)
	}
	peerIDRaw = append(peerIDRaw, opts.PeerIDBlacklist...)
	clientRaw = append(clientRaw, opts.ClientNameBlacklist...)

	peerRules := rules.ParseStringRules(peerIDRaw)
	clientRules := rules.ParseStringRules(clientRaw)
	return func() {
		e.mu.Lock()
		if e.opts.ExternalBanListURL != opts.ExternalBanListURL {
			e.externalIPList.Store(rules.NewEmptyIPList())
			e.externalRuleCount.Store(0)
		}
		e.opts = opts
		e.banPeerIdReg = peerRe
		e.banClientReg = clientRe
		e.peerIDRules = peerRules
		e.clientNameRules = clientRules
		e.mu.Unlock()
		e.pcb.UpdateConfig(opts.PCB)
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
	if _, err := e.store.MarkUnbannedByIP(ctx, strings.TrimSpace(ip)); err != nil {
		return err
	}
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
	key := "qbit.managed." + e.opts.DownloaderID
	e.mu.RUnlock()
	active := bans[:0]
	ips := make([]string, 0, len(bans))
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
	}
	if q == nil || (q == e.syncedQbit && slices.Equal(ips, e.syncedIPs)) {
		return active, nil
	}
	// 只有完整写入并记录成功，才允许下一轮跳过同步。
	e.syncedQbit = nil
	previous, err := e.store.ManagedIPs(ctx, key)
	if err != nil {
		return nil, err
	}
	current, err := q.BannedIPs(ctx)
	if err != nil {
		return nil, err
	}
	owned := make(map[string]bool, len(previous))
	for _, ip := range previous {
		owned[ip] = true
	}
	manual := make(map[string]bool)
	for _, ip := range current {
		if !owned[ip] {
			manual[ip] = true
		}
	}
	full := make([]string, 0, len(manual)+len(ips))
	for ip := range manual {
		full = append(full, ip)
	}
	var managed []string
	for _, ip := range ips {
		if !manual[ip] {
			full = append(full, ip)
			managed = append(managed, ip)
		}
	}
	slices.Sort(full)
	// 请求超时时服务端可能已经生效，提前记录本次可能新增的地址。
	for _, ip := range managed {
		if !owned[ip] {
			previous = append(previous, ip)
		}
	}
	if err = e.store.SetMeta(ctx, key, strings.Join(previous, "\n")); err != nil {
		return nil, err
	}
	if err = q.BanIps(ctx, full); err != nil {
		return nil, err
	}
	if err = e.store.SetMeta(ctx, key, strings.Join(managed, "\n")); err != nil {
		return nil, err
	}
	e.syncedQbit = q
	e.syncedIPs = ips
	return active, nil
}

type banDecision struct {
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
	peerRe := e.banPeerIdReg
	clientRe := e.banClientReg
	peerIDRules := e.peerIDRules
	clientNameRules := e.clientNameRules
	e.mu.RUnlock()
	rangeSnapshot := make(map[netip.Prefix]int64)
	if opts.AutoRangeBan {
		for _, ban := range active {
			if ban.DirectUntil <= nowMs {
				continue
			}
			if pfx, err := autoRangePrefix(ban.IP); err == nil {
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

	var (
		addedMu    sync.Mutex
		newBans    []store.BanRecord
		pcbBatch   []store.PCBState
		swarmBatch []store.SwarmObservation
	)

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(5)

	for _, t := range torrents {
		if t.UpSpeed <= 0 {
			continue
		}
		t := t
		g.Go(func() error {
			peers, err := q.GetPeers(gctx, t.Hash)
			if err != nil {
				return err
			}
			if len(peers) == 0 {
				return nil
			}
			isPriv, known := q.ResolveIsPrivate(gctx, t)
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
			for _, p := range peers {
				if known && btnClient.CanSubmitSwarm(isPriv) && isAcceptableSwarmPeer(p) {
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
				dec, shouldBan := e.evaluatePeer(gctx, pcb, t, p, now, opts, btnClient, peerRe, clientRe, peerIDRules, clientNameRules, extIPList, rangeSnapshot)
				if !shouldBan {
					continue
				}
				until := expireAtMs
				if dec.rangeExpiry > 0 {
					until = min(until, dec.rangeExpiry)
				}
				rec := store.BanRecord{
					BanAt:              nowMs,
					ExpireAt:           until,
					Unbanned:           false,
					Reportable:         dec.reportable && known && btnClient.CanSubmitBans(isPriv),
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
			addedMu.Unlock()
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		e.lastScanErr.Store(err.Error())
		return err
	}

	if err := e.store.UpsertPCBStates(ctx, pcbBatch); err != nil {
		return fmt.Errorf("写入 PCB 状态: %w", err)
	}
	for _, rec := range newBans {
		if _, err := e.store.InsertBan(ctx, rec); err != nil {
			return fmt.Errorf("写入封禁记录: %w", err)
		}
		log.Printf("BAN ip=%s port=%d peerID=%q client=%q torrent=%q module=%s rule=%s uploaded=%s progress=%.2f%%",
			rec.PeerIP, rec.PeerPort, rec.PeerID, rec.PeerClientName, rec.TorrentName, rec.Module, rec.Rule, units.HumanSize(float64(rec.ToPeerTraffic)), rec.PeerProgress*100)
	}
	if len(newBans) > 0 {
		if _, err := e.syncBans(ctx, q, nil); err != nil {
			return err
		}
	}
	if err := e.store.UpsertSwarmObservations(ctx, swarmBatch); err != nil {
		return fmt.Errorf("写入 Swarm 状态: %w", err)
	}

	e.lastScanAt.Store(nowMs)
	e.lastScanErr.Store("")
	return nil
}

func (e *Engine) evaluatePeer(
	ctx context.Context,
	pcb *rules.ProgressCheatBlocker,
	t qbittorrent.TorrentsInfo,
	p qbittorrent.Peer,
	now time.Time,
	opts Options,
	btnClient *btn.Client,
	peerRe, clientRe *regexp.Regexp,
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

	// 3. PeerID / ClientName Blacklist (aligned with Java defaults + custom regex)
	if peerRe != nil && peerRe.MatchString(p.PeerIdClient) {
		return banDecision{
			reportable:     true,
			module:         "banxunlei.peer-id-blacklist",
			rule:           "regex:" + opts.BanPeerIdReg,
			description:    "Matched custom PeerID regex",
			structuredData: marshalSD(map[string]any{"peerId": p.PeerIdClient}),
		}, true
	}
	if clientRe != nil && clientRe.MatchString(p.Client) {
		return banDecision{
			reportable:     true,
			module:         "banxunlei.client-name-blacklist",
			rule:           "regex:" + opts.BanClientReg,
			description:    "Matched custom ClientName regex",
			structuredData: marshalSD(map[string]any{"clientName": p.Client}),
		}, true
	}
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

	// 5. Progress Cheat Blocker (aligned with Java PCB)
	if pcbRes := pcb.Check(ctx, t, p, now); pcbRes.Ban {
		return banDecision{
			reportable:     true,
			module:         "banxunlei.progress-cheat-blocker",
			rule:           pcbRes.Rule,
			description:    pcbRes.Description,
			structuredData: pcbRes.StructuredData,
		}, true
	}

	// 6. BTN rule_peer_identity (cloud identity rules; not reported back to BTN to prevent feedback loops)
	if btnClient != nil {
		if ruleName, desc, ok := btnClient.MatchPeerIdentity(p.PeerIdClient, p.Client, p.IP, p.Port); ok {
			return banDecision{
				reportable:     false,
				module:         "banxunlei.btn-peer-identity",
				rule:           ruleName,
				description:    desc,
				structuredData: marshalSD(map[string]any{"rule": ruleName}),
			}, true
		}
	}

	// 7. IP-based rules (skipped if matched BTN permissive list; never reported back to BTN)
	if !permissive {
		if btnClient != nil {
			if comment, ok := btnClient.MatchDeny(p.IP); ok {
				return banDecision{
					reportable:     false,
					module:         "banxunlei.btn-ip-denylist",
					rule:           "btn-ip-denylist",
					description:    "Matched BTN IP DenyList: " + comment,
					structuredData: marshalSD(map[string]any{"comment": comment}),
				}, true
			}
		}
		if comment, ok := extIPList.Match(p.IP); ok {
			return banDecision{
				reportable:     false,
				module:         "banxunlei.external-ip-list",
				rule:           "external-ip-list",
				description:    "Matched external IP ban list: " + comment,
				structuredData: marshalSD(map[string]any{"comment": comment}),
			}, true
		}
		if opts.AutoRangeBan {
			if pfx, err := autoRangePrefix(p.IP); err == nil {
				if until := rangeSnapshot[pfx]; until > now.UnixMilli() {
					return banDecision{
						reportable:     false,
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

func autoRangePrefix(ip string) (netip.Prefix, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return netip.Prefix{}, err
	}
	addr = addr.Unmap()
	if addr.Is6() {
		return addr.Prefix(48)
	}
	return addr.Prefix(24)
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

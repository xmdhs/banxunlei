package engine

import (
	"context"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/xmdhs/banxunlei/internal/rules"
	"github.com/xmdhs/banxunlei/internal/store"
	"github.com/xmdhs/banxunlei/qbittorrent"
)

type ActivePeerSnapshot struct {
	IP         string  `json:"ip"`
	Port       int     `json:"port"`
	Client     string  `json:"client"`
	PeerID     string  `json:"peer_id"`
	Progress   float64 `json:"progress"`
	Flags      string  `json:"flags"`
	Uploaded   int64   `json:"uploaded"`
	Downloaded int64   `json:"downloaded"`
	Banned     bool    `json:"banned"`
}

type ActiveTorrentSnapshot struct {
	Hash      string               `json:"hash"`
	Name      string               `json:"name"`
	Size      int64                `json:"size"`
	Progress  float64              `json:"progress"`
	UpSpeed   int64                `json:"up_speed"`
	IsPrivate bool                 `json:"is_private"`
	PeerCount int                  `json:"peer_count"`
	Peers     []ActivePeerSnapshot `json:"peers"`
}

type ActiveSnapshot struct {
	UpdatedAt     int64                   `json:"updated_at"`
	TotalTorrents int                     `json:"total_torrents"`
	TotalPeers    int                     `json:"total_peers"`
	Torrents      []ActiveTorrentSnapshot `json:"torrents"`
}

type RulesSnapshot struct {
	UseJavaDefaults        bool                       `json:"use_java_defaults"`
	EnableBuiltinRules     bool                       `json:"enable_builtin_rules"`
	AutoRangeBan           bool                       `json:"auto_range_ban"`
	AutoRangeBanConfig     rules.AutoRangeBanConfig   `json:"auto_range_ban_config"`
	AntiVampire            rules.AntiVampireConfig    `json:"anti_vampire"`
	MultiDialing           rules.MultiDialingConfig   `json:"multi_dialing"`
	IdleConnection         rules.IdleConnectionConfig `json:"idle_connection"`
	DefaultPeerIDRules     []string                   `json:"default_peer_id_rules"`
	DefaultClientNameRules []string                   `json:"default_client_name_rules"`
	CustomPeerIDRules      []string                   `json:"custom_peer_id_rules"`
	CustomClientNameRules  []string                   `json:"custom_client_name_rules"`
	BuiltinScripts         []string                   `json:"builtin_scripts"`
	PCB                    rules.PCBConfig            `json:"pcb"`
	ExternalBanListURL     string                     `json:"external_ban_list_url"`
	ExternalRuleCount      int64                      `json:"external_rule_count"`
	BTNEnabled             bool                       `json:"btn_enabled"`
	BTNDenyCount           int                        `json:"btn_deny_count"`
	BTNAllowCount          int                        `json:"btn_allow_count"`
	BTNPermissiveCount     int                        `json:"btn_permissive_count"`
	BTNPeerIdentityCount   int                        `json:"btn_peer_identity_count"`
}

func (e *Engine) ActiveSnapshot() ActiveSnapshot {
	if snap := e.activeSnapshot.Load(); snap != nil {
		return *snap
	}
	return ActiveSnapshot{Torrents: []ActiveTorrentSnapshot{}}
}

func (e *Engine) ManualBanIP(ctx context.Context, q *qbittorrent.Qbit, ip, reason string, duration time.Duration) error {
	ip = strings.TrimSpace(ip)
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return fmt.Errorf("无效的 IP 地址: %w", err)
	}
	ip = addr.Unmap().String()

	e.mu.RLock()
	defaultDur := e.opts.BanDuration
	e.mu.RUnlock()
	if duration <= 0 {
		duration = defaultDur
	}
	if duration <= 0 {
		duration = 12 * time.Hour
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "WebUI 手动封禁"
	}

	now := time.Now()
	nowMs := now.UnixMilli()
	rec := store.BanRecord{
		BanAt:          nowMs,
		ExpireAt:       now.Add(duration).UnixMilli(),
		Unbanned:       false,
		Reportable:     false,
		PeerIP:         ip,
		Module:         "Manual",
		Rule:           "manual",
		Description:    reason,
		StructuredData: marshalSD(map[string]any{"source": "webui", "reason": reason}),
	}

	e.syncMu.Lock()
	defer e.syncMu.Unlock()
	if _, err := e.store.InsertBan(ctx, rec); err != nil {
		return fmt.Errorf("写入手动封禁记录: %w", err)
	}
	_, err = e.syncBans(ctx, q, nil)
	return err
}

func (e *Engine) UnbanAll(ctx context.Context, q *qbittorrent.Qbit) (int64, error) {
	e.syncMu.Lock()
	defer e.syncMu.Unlock()
	n, err := e.store.MarkAllUnbanned(ctx, time.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	e.multiDial.Clear()
	if _, err := e.syncBans(ctx, q, nil); err != nil {
		return n, err
	}
	return n, nil
}

func (e *Engine) RulesSnapshot() RulesSnapshot {
	e.mu.RLock()
	opts := e.opts
	b := e.btn
	e.mu.RUnlock()

	var defPeer, defClient []string
	if opts.UseJavaDefaults {
		defPeer = append([]string(nil), rules.DefaultJavaPeerIDRules...)
		defClient = append([]string(nil), rules.DefaultJavaClientNameRules...)
	} else {
		defPeer = []string{}
		defClient = []string{}
	}
	customPeer := append([]string(nil), opts.PeerIDBlacklist...)
	if customPeer == nil {
		customPeer = []string{}
	}
	customClient := append([]string(nil), opts.ClientNameBlacklist...)
	if customClient == nil {
		customClient = []string{}
	}
	builtin := []string{}
	if opts.EnableBuiltinRules {
		builtin = []string{
			"2e0-61ff-fe (异常 IPv6 EUI-64 MAC 特征)",
			"dot-1-ipv6-tr296 (伪造 Transmission 2.96 IPv6 特征)",
			"gopeed-random-peerid (Gopeed 随机 PeerID 特征)",
			"name-id-verify (客户端名与 PeerID 一致性校验)",
		}
	}

	snap := RulesSnapshot{
		UseJavaDefaults:        opts.UseJavaDefaults,
		EnableBuiltinRules:     opts.EnableBuiltinRules,
		AutoRangeBan:           opts.AutoRangeBan.Enabled,
		AutoRangeBanConfig:     opts.AutoRangeBan,
		AntiVampire:            opts.AntiVampire,
		MultiDialing:           opts.MultiDialing,
		IdleConnection:         opts.IdleConnection,
		DefaultPeerIDRules:     defPeer,
		DefaultClientNameRules: defClient,
		CustomPeerIDRules:      customPeer,
		CustomClientNameRules:  customClient,
		BuiltinScripts:         builtin,
		PCB:                    opts.PCB,
		ExternalBanListURL:     opts.ExternalBanListURL,
		ExternalRuleCount:      e.ExternalRuleCount(),
	}
	if b != nil {
		st := b.Status()
		snap.BTNEnabled = st.Enabled
		snap.BTNDenyCount, snap.BTNAllowCount, snap.BTNPermissiveCount, snap.BTNPeerIdentityCount = b.RuleCounts()
	}
	return snap
}

func sortActiveTorrents(list []ActiveTorrentSnapshot) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].PeerCount != list[j].PeerCount {
			return list[i].PeerCount > list[j].PeerCount
		}
		if list[i].UpSpeed != list[j].UpSpeed {
			return list[i].UpSpeed > list[j].UpSpeed
		}
		return list[i].Name < list[j].Name
	})
}

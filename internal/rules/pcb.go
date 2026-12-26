package rules

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"sync"
	"time"

	"github.com/xmdhs/banxunlei/internal/store"
	"github.com/xmdhs/banxunlei/qbittorrent"
)

// PCBConfig mirrors PeerBanHelper's progress-cheat-blocker defaults.
type PCBConfig struct {
	Enabled                 bool    `json:"Enabled"`
	MinimumSize             int64   `json:"MinimumSize"`
	MaximumDifference       float64 `json:"MaximumDifference"`
	RewindMaximumDifference float64 `json:"RewindMaximumDifference"`
	BlockExcessiveClients   bool    `json:"BlockExcessiveClients"`
	ExcessiveThreshold      float64 `json:"ExcessiveThreshold"`
	IPv4PrefixLength        int     `json:"IPv4PrefixLength"`
	IPv6PrefixLength        int     `json:"IPv6PrefixLength"`
	MaxWaitDurationMs       int64   `json:"MaxWaitDurationMs"`
	PersistDurationMs       int64   `json:"PersistDurationMs"`
}

func DefaultPCBConfig() PCBConfig {
	return PCBConfig{
		Enabled:                 true,
		MinimumSize:             50_000_000,
		MaximumDifference:       0.1,
		RewindMaximumDifference: 0.07,
		BlockExcessiveClients:   true,
		ExcessiveThreshold:      1.5,
		IPv4PrefixLength:        32,
		IPv6PrefixLength:        56,
		MaxWaitDurationMs:       30_000,
		PersistDurationMs:       1_209_600_000, // 14 days
	}
}

func (c *PCBConfig) FillDefaults() {
	def := DefaultPCBConfig()
	if c.MinimumSize <= 0 {
		c.MinimumSize = def.MinimumSize
	}
	if c.MaximumDifference <= 0 {
		c.MaximumDifference = def.MaximumDifference
	}
	if c.ExcessiveThreshold <= 0 {
		c.ExcessiveThreshold = def.ExcessiveThreshold
	}
	if c.IPv4PrefixLength <= 0 || c.IPv4PrefixLength > 32 {
		c.IPv4PrefixLength = def.IPv4PrefixLength
	}
	if c.IPv6PrefixLength <= 0 || c.IPv6PrefixLength > 128 {
		c.IPv6PrefixLength = def.IPv6PrefixLength
	}
	if c.MaxWaitDurationMs <= 0 {
		c.MaxWaitDurationMs = def.MaxWaitDurationMs
	}
	if c.PersistDurationMs <= 0 {
		c.PersistDurationMs = def.PersistDurationMs
	}
}

type PCBResult struct {
	Ban            bool
	Rule           string
	Description    string
	StructuredData string
}

// ProgressCheatBlocker implements PeerBanHelper's ProgressCheatBlocker algorithm:
// per-address & per-prefix incremental upload tracking, excessive download check,
// progress difference check with delay window, and progress rewind detection.
type ProgressCheatBlocker struct {
	mu     sync.Mutex
	cfg    PCBConfig
	store  *store.Store
	states map[string]store.PCBState
	dirty  map[string]store.PCBState
}

func NewProgressCheatBlocker(cfg PCBConfig, st *store.Store) *ProgressCheatBlocker {
	cfg.FillDefaults()
	return &ProgressCheatBlocker{cfg: cfg, store: st}
}

func (pcb *ProgressCheatBlocker) UpdateConfig(cfg PCBConfig) {
	cfg.FillDefaults()
	pcb.mu.Lock()
	pcb.cfg = cfg
	pcb.mu.Unlock()
}

func (pcb *ProgressCheatBlocker) CleanupExpired(ctx context.Context) (int64, error) {
	if pcb.store == nil {
		return 0, nil
	}
	pcb.mu.Lock()
	dur := pcb.cfg.PersistDurationMs
	pcb.mu.Unlock()
	if dur <= 0 {
		return 0, nil
	}
	return pcb.store.CleanupPCBStateBefore(ctx, time.Now().UnixMilli()-dur)
}

// 每个种子只由本轮的一个扫描任务处理，不同种子不共享状态锁。
func (pcb *ProgressCheatBlocker) ForTorrent(ctx context.Context, torrent qbittorrent.TorrentsInfo, peers []qbittorrent.Peer) (*ProgressCheatBlocker, error) {
	pcb.mu.Lock()
	cfg := pcb.cfg
	pcb.mu.Unlock()
	batch := &ProgressCheatBlocker{cfg: cfg, dirty: make(map[string]store.PCBState)}
	if !cfg.Enabled || torrent.EffectiveSize() < cfg.MinimumSize || pcb.store == nil {
		return batch, nil
	}
	keys := make([]string, 0, len(peers)*2)
	for _, p := range peers {
		if p.UpSpeed <= 0 {
			continue
		}
		a, b, _ := stateKeys(cfg, torrent, p)
		if a != "" {
			keys = append(keys, a, b)
		}
	}
	var err error
	batch.states, err = pcb.store.LoadPCBStates(ctx, keys)
	return batch, err
}

func (pcb *ProgressCheatBlocker) PendingStates() map[string]store.PCBState { return pcb.dirty }

func stateKeys(cfg PCBConfig, torrent qbittorrent.TorrentsInfo, peer qbittorrent.Peer) (string, string, string) {
	addr, err := netip.ParseAddr(peer.IP)
	if err != nil {
		return "", "", ""
	}
	addr = addr.Unmap()
	prefixBits := cfg.IPv4PrefixLength
	if addr.Is6() {
		prefixBits = cfg.IPv6PrefixLength
	}
	prefix := netip.PrefixFrom(addr, prefixBits).Masked().String()

	addrKey := fmt.Sprintf("addr|%s|%s", torrent.Hash, addr.String())
	rangeKey := fmt.Sprintf("range|%s|%s", torrent.Hash, prefix)

	return addrKey, rangeKey, prefix
}

func (pcb *ProgressCheatBlocker) Check(ctx context.Context, torrent qbittorrent.TorrentsInfo, peer qbittorrent.Peer, now time.Time) PCBResult {
	pcb.mu.Lock()
	cfg := pcb.cfg
	pcb.mu.Unlock()

	if !cfg.Enabled {
		return PCBResult{}
	}
	if peer.IsHandshaking() || peer.UpSpeed <= 0 {
		return PCBResult{}
	}
	torrentSize := torrent.EffectiveSize()
	if torrentSize < cfg.MinimumSize {
		return PCBResult{}
	}
	addrKey, rangeKey, prefix := stateKeys(cfg, torrent, peer)
	if addrKey == "" {
		return PCBResult{}
	}
	nowMs := now.UnixMilli()

	pcb.mu.Lock()
	defer pcb.mu.Unlock()

	addrState := pcb.loadState(ctx, addrKey)
	rangeState := pcb.loadState(ctx, rangeKey)

	var incremental int64
	if peer.Uploaded < addrState.LastReportUploaded {
		incremental = peer.Uploaded
	} else {
		incremental = peer.Uploaded - addrState.LastReportUploaded
	}
	if incremental < 0 {
		incremental = 0
	}

	addrState.TrackingUploaded += incremental
	rangeState.TrackingUploaded += incremental

	computedUploaded := max(peer.Uploaded, max(addrState.TrackingUploaded, rangeState.TrackingUploaded))
	computedProgress := float64(computedUploaded) / float64(torrentSize)
	clientProgress := peer.Progress

	sd := map[string]any{
		"torrentSize":       torrentSize,
		"peerUploaded":      peer.Uploaded,
		"computedUploaded":  computedUploaded,
		"computedProgress":  computedProgress,
		"clientProgress":    clientProgress,
		"lastReportProg":    addrState.LastReportProgress,
		"prefix":            prefix,
		"uploadedIncrement": incremental,
	}

	defer func() {
		addrState.LastReportUploaded = peer.Uploaded
		rangeState.LastReportUploaded = peer.Uploaded
		if peer.Progress != 0 {
			addrState.LastReportProgress = peer.Progress
			rangeState.LastReportProgress = peer.Progress
		}
		if torrent.Completed > addrState.LastTorrentCompleted {
			addrState.LastTorrentCompleted = torrent.Completed
		}
		if torrent.Completed > rangeState.LastTorrentCompleted {
			rangeState.LastTorrentCompleted = torrent.Completed
		}
		addrState.LastTimeSeen = nowMs
		rangeState.LastTimeSeen = nowMs
		pcb.saveState(ctx, addrState)
		pcb.saveState(ctx, rangeState)
	}()

	// 1. Excessive download check
	if cfg.BlockExcessiveClients {
		thresholdBytes := float64(torrentSize) * cfg.ExcessiveThreshold
		if float64(computedUploaded) > thresholdBytes {
			sd["reason"] = "excessive_download"
			sd["excessiveThreshold"] = cfg.ExcessiveThreshold
			return PCBResult{
				Ban:            true,
				Rule:           "pcb-excessive-download",
				Description:    fmt.Sprintf("Excessive download: uploaded=%d > %.0f (%.2fx of torrent %d)", computedUploaded, thresholdBytes, cfg.ExcessiveThreshold, torrentSize),
				StructuredData: mustJSON(sd),
			}
		}
	}

	// 2. Progress rewind check (applies when client's reported progress drops beyond tolerance)
	if cfg.RewindMaximumDifference >= 0 {
		lastProg := max(addrState.LastReportProgress, rangeState.LastReportProgress)
		if lastProg > 0 && clientProgress < lastProg {
			rewind := lastProg - clientProgress
			if rewind > cfg.RewindMaximumDifference {
				sd["reason"] = "progress_rewind"
				sd["rewind"] = rewind
				return PCBResult{
					Ban:            true,
					Rule:           "pcb-progress-rewind",
					Description:    fmt.Sprintf("Progress rewind: reported %.2f%% dropped from %.2f%% (diff %.2f%% > %.2f%%)", clientProgress*100, lastProg*100, rewind*100, cfg.RewindMaximumDifference*100),
					StructuredData: mustJSON(sd),
				}
			}
		}
	}

	// 进度追平或回到容差内时清除旧窗口，只有持续异常才封禁。
	diff := computedProgress - clientProgress
	if diff <= cfg.MaximumDifference {
		addrState.BanDelayWindowEnd = 0
		rangeState.BanDelayWindowEnd = 0
	} else if addrState.BanDelayWindowEnd == 0 {
		addrState.BanDelayWindowEnd = nowMs + cfg.MaxWaitDurationMs
		rangeState.BanDelayWindowEnd = addrState.BanDelayWindowEnd
	} else if nowMs >= addrState.BanDelayWindowEnd {
		sd["reason"] = "progress_difference"
		sd["difference"] = diff
		return PCBResult{
			Ban: true, Rule: "pcb-progress-difference",
			Description:    fmt.Sprintf("Incorrect progress: reported %.2f%%, computed %.2f%% (diff %.2f%% > %.2f%%)", clientProgress*100, computedProgress*100, diff*100, cfg.MaximumDifference*100),
			StructuredData: mustJSON(sd),
		}
	}

	return PCBResult{}
}

func (pcb *ProgressCheatBlocker) loadState(ctx context.Context, key string) store.PCBState {
	if pcb.states != nil {
		if st, ok := pcb.states[key]; ok {
			return st
		}
		return store.PCBState{Key: key}
	}
	if pcb.store == nil {
		return store.PCBState{Key: key}
	}
	st, _, err := pcb.store.GetPCBState(ctx, key)
	if err != nil {
		return store.PCBState{Key: key}
	}
	return st
}

func (pcb *ProgressCheatBlocker) saveState(ctx context.Context, st store.PCBState) {
	if pcb.states != nil {
		pcb.states[st.Key] = st
		pcb.dirty[st.Key] = st
		return
	}
	if pcb.store == nil {
		return
	}
	_ = pcb.store.UpsertPCBState(ctx, st)
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

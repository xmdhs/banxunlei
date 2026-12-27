package rules

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/netip"
	"sync"
	"time"

	"github.com/xmdhs/banxunlei/internal/store"
	"github.com/xmdhs/banxunlei/qbittorrent"
)

// PCBConfig mirrors PeerBanHelper's progress-cheat-blocker defaults.
type PCBConfig struct {
	Enabled                            bool    `json:"Enabled"`
	BanDurationMs                      int64   `json:"BanDurationMs"`
	MinimumSize                        int64   `json:"MinimumSize"`
	MaximumDifference                  float64 `json:"MaximumDifference"`
	RewindMaximumDifference            float64 `json:"RewindMaximumDifference"`
	BlockExcessiveClients              bool    `json:"BlockExcessiveClients"`
	ExcessiveThreshold                 float64 `json:"ExcessiveThreshold"`
	IPv4PrefixLength                   int     `json:"IPv4PrefixLength"`
	IPv6PrefixLength                   int     `json:"IPv6PrefixLength"`
	MaxWaitDurationMs                  int64   `json:"MaxWaitDurationMs"`
	PersistDurationMs                  int64   `json:"PersistDurationMs"`
	FastPcbTestPercentage              float64 `json:"FastPcbTestPercentage"`
	FastPcbTestBlockDurationMs         int64   `json:"FastPcbTestBlockDurationMs"`
	BlockAbnormalColdStart             bool    `json:"BlockAbnormalColdStart"`
	AbnormalColdStartTorrentSizeLimit  int64   `json:"AbnormalColdStartTorrentSizeLimit"`
	AbnormalColdStartDetectionProgress float64 `json:"AbnormalColdStartDetectionProgress"`
	AbnormalColdStartDetectionSize     int64   `json:"AbnormalColdStartDetectionSize"`
	AbnormalColdStartMinimumProgress   float64 `json:"AbnormalColdStartMinimumProgress"`
}

func DefaultPCBConfig() PCBConfig {
	return PCBConfig{
		Enabled:                            true,
		BanDurationMs:                      2_592_000_000, // 30 days
		MinimumSize:                        50_000_000,
		MaximumDifference:                  0.1,
		RewindMaximumDifference:            0.07,
		BlockExcessiveClients:              true,
		ExcessiveThreshold:                 1.5,
		IPv4PrefixLength:                   32,
		IPv6PrefixLength:                   56,
		MaxWaitDurationMs:                  30_000,
		PersistDurationMs:                  1_209_600_000, // 14 days
		FastPcbTestPercentage:              0.1,
		FastPcbTestBlockDurationMs:         15_000,
		BlockAbnormalColdStart:             true,
		AbnormalColdStartTorrentSizeLimit:  21_474_836_480, // 20 GiB
		AbnormalColdStartDetectionProgress: 0.0006,
		AbnormalColdStartDetectionSize:     1_073_741_824, // 1 GiB
		AbnormalColdStartMinimumProgress:   0.0003,
	}
}

func (c *PCBConfig) FillDefaults() {
	def := DefaultPCBConfig()
	if c.BanDurationMs <= 0 {
		c.BanDurationMs = def.BanDurationMs
	}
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
	if c.FastPcbTestBlockDurationMs <= 0 {
		c.FastPcbTestBlockDurationMs = def.FastPcbTestBlockDurationMs
	}
	if c.AbnormalColdStartTorrentSizeLimit <= 0 {
		c.AbnormalColdStartTorrentSizeLimit = def.AbnormalColdStartTorrentSizeLimit
	}
	if c.AbnormalColdStartDetectionProgress <= 0 {
		c.AbnormalColdStartDetectionProgress = def.AbnormalColdStartDetectionProgress
	}
	if c.AbnormalColdStartDetectionSize <= 0 {
		c.AbnormalColdStartDetectionSize = def.AbnormalColdStartDetectionSize
	}
	if c.AbnormalColdStartMinimumProgress <= 0 {
		c.AbnormalColdStartMinimumProgress = def.AbnormalColdStartMinimumProgress
	}
}

type PCBResult struct {
	Ban            bool
	Reportable     bool
	BanDurationMs  int64
	Rule           string
	Description    string
	StructuredData string
}

// ProgressCheatBlocker implements PeerBanHelper's ProgressCheatBlocker algorithm:
// per-address & per-prefix incremental upload tracking, excessive download check,
// abnormal cold-start check, progress difference check with delay window,
// progress rewind detection, and fast PCB disconnect test.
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

	resetDelayWindow := func() {
		addrState.BanDelayWindowEnd = 0
		rangeState.BanDelayWindowEnd = 0
	}
	checkDelayWindow := func() bool {
		if addrState.BanDelayWindowEnd == 0 && rangeState.BanDelayWindowEnd == 0 {
			end := nowMs + cfg.MaxWaitDurationMs
			addrState.BanDelayWindowEnd = end
			rangeState.BanDelayWindowEnd = end
			return false
		}
		if (addrState.BanDelayWindowEnd > 0 && nowMs >= addrState.BanDelayWindowEnd) ||
			(rangeState.BanDelayWindowEnd > 0 && nowMs >= rangeState.BanDelayWindowEnd) {
			resetDelayWindow()
			return true
		}
		return false
	}

	// 1. Excessive download check
	if cfg.BlockExcessiveClients {
		thresholdBytes := float64(torrentSize) * cfg.ExcessiveThreshold
		if float64(computedUploaded) > thresholdBytes {
			resetDelayWindow()
			sd["reason"] = "excessive_download"
			sd["excessiveThreshold"] = cfg.ExcessiveThreshold
			return PCBResult{
				Ban:            true,
				Reportable:     true,
				BanDurationMs:  cfg.BanDurationMs,
				Rule:           "pcb-excessive-download",
				Description:    fmt.Sprintf("Excessive download: uploaded=%d > %.0f (%.2fx of torrent %d)", computedUploaded, thresholdBytes, cfg.ExcessiveThreshold, torrentSize),
				StructuredData: mustJSON(sd),
			}
		}
	}

	delayPending := false

	// 2. Abnormal cold-start check (aligned with Java PBH: threshold is max(ceil(size*progress), detectionSize)
	// and checks single-address uploaded bytes rather than shared range bytes).
	if cfg.BlockAbnormalColdStart && torrentSize >= cfg.AbnormalColdStartTorrentSizeLimit && computedProgress > clientProgress {
		calcDetectionSize := int64(math.Ceil(float64(torrentSize) * cfg.AbnormalColdStartDetectionProgress))
		actualDetectionSize := max(calcDetectionSize, cfg.AbnormalColdStartDetectionSize)
		addressUploaded := max(peer.Uploaded, addrState.TrackingUploaded)
		if addressUploaded >= actualDetectionSize && clientProgress < cfg.AbnormalColdStartMinimumProgress {
			delayPending = true
			if checkDelayWindow() {
				sd["reason"] = "abnormal_cold_start"
				sd["actualDetectionSize"] = actualDetectionSize
				sd["coldStartAddressUploaded"] = addressUploaded
				return PCBResult{
					Ban:            true,
					Reportable:     true,
					BanDurationMs:  cfg.BanDurationMs,
					Rule:           "pcb-abnormal-cold-start",
					Description:    fmt.Sprintf("Abnormal cold start: uploaded=%d (%.4f%%, threshold=%dB) on %dB torrent with reported progress %.4f%%", addressUploaded, float64(addressUploaded)/float64(torrentSize)*100, actualDetectionSize, torrentSize, clientProgress*100),
					StructuredData: mustJSON(sd),
				}
			}
		}
	}

	// 3. Progress rewind check (aligned with Java PBH: disabled when <= 0; skip when computedProgress <= clientProgress;
	// 0% reported progress uses delay window to avoid reconnect false positives)
	if cfg.RewindMaximumDifference > 0 && computedProgress > clientProgress {
		lastProg := max(addrState.LastReportProgress, rangeState.LastReportProgress)
		if lastProg > 0 && clientProgress < lastProg {
			rewind := lastProg - clientProgress
			if rewind > cfg.RewindMaximumDifference {
				if clientProgress == 0 {
					delayPending = true
					if checkDelayWindow() {
						sd["reason"] = "progress_rewind"
						sd["rewind"] = rewind
						return PCBResult{
							Ban:            true,
							Reportable:     true,
							BanDurationMs:  cfg.BanDurationMs,
							Rule:           "pcb-progress-rewind",
							Description:    fmt.Sprintf("Progress rewind: reported %.2f%% dropped from %.2f%% (diff %.2f%% > %.2f%%)", clientProgress*100, lastProg*100, rewind*100, cfg.RewindMaximumDifference*100),
							StructuredData: mustJSON(sd),
						}
					}
				} else {
					resetDelayWindow()
					sd["reason"] = "progress_rewind"
					sd["rewind"] = rewind
					return PCBResult{
						Ban:            true,
						Reportable:     true,
						BanDurationMs:  cfg.BanDurationMs,
						Rule:           "pcb-progress-rewind",
						Description:    fmt.Sprintf("Progress rewind: reported %.2f%% dropped from %.2f%% (diff %.2f%% > %.2f%%)", clientProgress*100, lastProg*100, rewind*100, cfg.RewindMaximumDifference*100),
						StructuredData: mustJSON(sd),
					}
				}
			}
		}
	}

	// 4. Progress difference check with delay window
	diff := computedProgress - clientProgress
	if diff > cfg.MaximumDifference {
		delayPending = true
		if checkDelayWindow() {
			sd["reason"] = "progress_difference"
			sd["difference"] = diff
			return PCBResult{
				Ban:            true,
				Reportable:     true,
				BanDurationMs:  cfg.BanDurationMs,
				Rule:           "pcb-progress-difference",
				Description:    fmt.Sprintf("Incorrect progress: reported %.2f%%, computed %.2f%% (diff %.2f%% > %.2f%%)", clientProgress*100, computedProgress*100, diff*100, cfg.MaximumDifference*100),
				StructuredData: mustJSON(sd),
			}
		}
	}

	if delayPending {
		return PCBResult{}
	}
	resetDelayWindow()

	// 5. Fast PCB test: once uploaded exceeds FastPcbTestPercentage of torrent size,
	// disconnect briefly (short unreportable ban) once per peer/range to test real progress reporting.
	if cfg.FastPcbTestPercentage > 0 && (!addrState.FastPCBTestDone || !rangeState.FastPCBTestDone) {
		if float64(computedUploaded) >= cfg.FastPcbTestPercentage*float64(torrentSize) {
			addrState.FastPCBTestDone = true
			rangeState.FastPCBTestDone = true
			sd["reason"] = "fast_pcb_test"
			sd["fastPcbTestPercentage"] = cfg.FastPcbTestPercentage
			return PCBResult{
				Ban:            true,
				Reportable:     false,
				BanDurationMs:  cfg.FastPcbTestBlockDurationMs,
				Rule:           "pcb-fast-test",
				Description:    fmt.Sprintf("Fast PCB disconnect test triggered at %.2f%% uploaded", computedProgress*100),
				StructuredData: mustJSON(sd),
			}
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

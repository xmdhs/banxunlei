package rules

import (
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xmdhs/banxunlei/qbittorrent"
)

const (
	IdleProtectByFlags                  = 0 // DETERMINED_BY_PEER_FLAGS
	IdleProtectAlwaysSeeding            = 1 // ALWAYS_SEEDING
	IdleProtectAlwaysSeedingDownloading = 2 // ALWAYS_SEEDING_AND_DOWNLOADING
)

// IdleConnectionConfig mirrors PeerBanHelper's idle-connection-dos-protection defaults.
type IdleConnectionConfig struct {
	Enabled                   bool    `json:"Enabled"`
	BanDurationMs             int64   `json:"BanDurationMs"`
	MaxAllowedIdleTimeMs      int64   `json:"MaxAllowedIdleTimeMs"`
	IdleSpeedThreshold        int64   `json:"IdleSpeedThreshold"`
	MinStatusChangePercentage float64 `json:"MinStatusChangePercentage"`
	ResetOnStatusChange       bool    `json:"ResetOnStatusChange"`
	ProtectMode               int     `json:"ProtectMode"`
}

func DefaultIdleConnectionConfig() IdleConnectionConfig {
	return IdleConnectionConfig{
		Enabled:                   false,
		BanDurationMs:             900_000, // 15 minutes
		MaxAllowedIdleTimeMs:      300_000, // 5 minutes
		IdleSpeedThreshold:        64,      // 64 B/s
		MinStatusChangePercentage: 0.001,
		ResetOnStatusChange:       true,
		ProtectMode:               IdleProtectByFlags,
	}
}

func (c *IdleConnectionConfig) FillDefaults() {
	def := DefaultIdleConnectionConfig()
	if c.BanDurationMs <= 0 {
		c.BanDurationMs = def.BanDurationMs
	}
	if c.MaxAllowedIdleTimeMs <= 0 {
		c.MaxAllowedIdleTimeMs = def.MaxAllowedIdleTimeMs
	}
	if c.IdleSpeedThreshold < 0 {
		c.IdleSpeedThreshold = def.IdleSpeedThreshold
	}
	if c.MinStatusChangePercentage < 0 {
		c.MinStatusChangePercentage = def.MinStatusChangePercentage
	}
	if c.ProtectMode < IdleProtectByFlags || c.ProtectMode > IdleProtectAlwaysSeedingDownloading {
		c.ProtectMode = def.ProtectMode
	}
}

type IdleConnectionResult struct {
	Ban            bool
	BanDurationMs  int64
	Rule           string
	Description    string
	StructuredData string
}

type idleEntry struct {
	startMs         int64
	startUploaded   int64
	startDownloaded int64
	startProgress   float64
	notHitCounter   int
}

// IdleConnectionProtector mirrors Java PeerBanHelper's IdleConnectionDosProtection.
type IdleConnectionProtector struct {
	mu      sync.Mutex
	cfg     IdleConnectionConfig
	entries map[string]*idleEntry
}

func NewIdleConnectionProtector(cfg IdleConnectionConfig) *IdleConnectionProtector {
	cfg.FillDefaults()
	return &IdleConnectionProtector{
		cfg:     cfg,
		entries: make(map[string]*idleEntry),
	}
}

func (ic *IdleConnectionProtector) UpdateConfig(cfg IdleConnectionConfig) {
	cfg.FillDefaults()
	ic.mu.Lock()
	ic.cfg = cfg
	if !cfg.Enabled {
		clear(ic.entries)
	}
	ic.mu.Unlock()
}

func IdleEntryKey(torrentHash string, peer qbittorrent.Peer) string {
	return torrentHash + "|" + net.JoinHostPort(strings.TrimSpace(peer.IP), strconv.Itoa(peer.Port))
}

func (ic *IdleConnectionProtector) Check(torrent qbittorrent.TorrentsInfo, peer qbittorrent.Peer, now time.Time) IdleConnectionResult {
	ic.mu.Lock()
	defer ic.mu.Unlock()

	cfg := ic.cfg
	if !cfg.Enabled {
		return IdleConnectionResult{}
	}

	key := IdleEntryKey(torrent.Hash, peer)
	seeding := torrent.IsSeeding()
	switch cfg.ProtectMode {
	case IdleProtectAlwaysSeeding:
		if !seeding {
			delete(ic.entries, key)
			return IdleConnectionResult{}
		}
	case IdleProtectByFlags:
		if seeding {
			// Lowercase 'u' means the peer is interested in downloading from us,
			// but our client is choking it (e.g. upload slots full / queued).
			// Uppercase 'U' (unchoked) or no interest flags are still monitored.
			if strings.ContainsRune(peer.Flags, 'u') {
				delete(ic.entries, key)
				return IdleConnectionResult{}
			}
		} else if strings.ContainsAny(peer.Flags, "dDuU") {
			delete(ic.entries, key)
			return IdleConnectionResult{}
		}
	case IdleProtectAlwaysSeedingDownloading:
		// protect both seeding and downloading
	}

	if peer.UpSpeed > cfg.IdleSpeedThreshold || peer.DlSpeed > cfg.IdleSpeedThreshold {
		delete(ic.entries, key)
		return IdleConnectionResult{}
	}

	nowMs := now.UnixMilli()
	entry, exists := ic.entries[key]
	if !exists {
		ic.entries[key] = &idleEntry{
			startMs:         nowMs,
			startUploaded:   peer.Uploaded,
			startDownloaded: peer.Downloaded,
			startProgress:   peer.Progress,
		}
		return IdleConnectionResult{}
	}

	// If peer reconnected on the same IP:port and counters reset, start a fresh tracking window.
	if peer.Uploaded < entry.startUploaded || peer.Downloaded < entry.startDownloaded {
		entry.startMs = nowMs
		entry.startUploaded = peer.Uploaded
		entry.startDownloaded = peer.Downloaded
		entry.startProgress = peer.Progress
		entry.notHitCounter = 0
		return IdleConnectionResult{}
	}

	entry.notHitCounter = 0
	elapsedMs := nowMs - entry.startMs
	if elapsedMs < 0 {
		elapsedMs = 0
	}

	deltaUp := peer.Uploaded - entry.startUploaded
	deltaDl := peer.Downloaded - entry.startDownloaded
	avgUp := (deltaUp * 1000) / (elapsedMs + 1)
	avgDl := (deltaDl * 1000) / (elapsedMs + 1)

	if avgUp > cfg.IdleSpeedThreshold || avgDl > cfg.IdleSpeedThreshold {
		delete(ic.entries, key)
		return IdleConnectionResult{}
	}

	if cfg.ResetOnStatusChange {
		pctChange := math.Abs(peer.Progress - entry.startProgress)
		if pctChange >= cfg.MinStatusChangePercentage {
			delete(ic.entries, key)
			return IdleConnectionResult{}
		}
	}

	if elapsedMs > cfg.MaxAllowedIdleTimeMs {
		delete(ic.entries, key)
		return IdleConnectionResult{
			Ban:           true,
			BanDurationMs: cfg.BanDurationMs,
			Rule:          "idle-connection-dos",
			Description:   fmt.Sprintf("Idle connection DoS protection: idle for %ds (avg up=%dB/s, dl=%dB/s)", elapsedMs/1000, avgUp, avgDl),
			StructuredData: mustJSON(map[string]any{
				"elapsedMs":   elapsedMs,
				"avgUpSpeed":  avgUp,
				"avgDlSpeed":  avgDl,
				"protectMode": cfg.ProtectMode,
				"seeding":     seeding,
			}),
		}
	}

	return IdleConnectionResult{}
}

// SweepUnseen increments the miss counter for tracked peers absent from the current scan
// and removes entries missed more than 5 consecutive scans (aligned with Java PBH).
func (ic *IdleConnectionProtector) SweepUnseen(seenKeys map[string]struct{}) {
	ic.mu.Lock()
	defer ic.mu.Unlock()

	if !ic.cfg.Enabled {
		return
	}
	for key, entry := range ic.entries {
		if _, ok := seenKeys[key]; ok {
			continue
		}
		entry.notHitCounter++
		if entry.notHitCounter > 5 {
			delete(ic.entries, key)
		}
	}
}

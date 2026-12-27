package rules

import (
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/xmdhs/banxunlei/qbittorrent"
)

// MultiDialingConfig mirrors PeerBanHelper's multi-dialing-blocker defaults.
type MultiDialingConfig struct {
	Enabled         bool  `json:"Enabled"`
	BanDurationMs   int64 `json:"BanDurationMs"`
	SubnetMaskV4    int   `json:"SubnetMaskV4"`
	SubnetMaskV6    int   `json:"SubnetMaskV6"`
	TolerateNumIPv4 int   `json:"TolerateNumIPv4"`
	TolerateNumIPv6 int   `json:"TolerateNumIPv6"`
	CacheLifespanS  int64 `json:"CacheLifespanS"`
	KeepHunting     bool  `json:"KeepHunting"`
	KeepHuntingTime int64 `json:"KeepHuntingTime"`
}

func DefaultMultiDialingConfig() MultiDialingConfig {
	return MultiDialingConfig{
		Enabled:         true,
		BanDurationMs:   1_296_000_000, // 15 days
		SubnetMaskV4:    24,
		SubnetMaskV6:    56,
		TolerateNumIPv4: 2,
		TolerateNumIPv6: 5,
		CacheLifespanS:  86_400, // 24 hours
		KeepHunting:     false,
		KeepHuntingTime: 2_592_000, // 30 days
	}
}

func (c *MultiDialingConfig) FillDefaults() {
	def := DefaultMultiDialingConfig()
	if c.BanDurationMs <= 0 {
		c.BanDurationMs = def.BanDurationMs
	}
	if c.SubnetMaskV4 <= 0 || c.SubnetMaskV4 > 32 {
		c.SubnetMaskV4 = def.SubnetMaskV4
	}
	if c.SubnetMaskV6 <= 0 || c.SubnetMaskV6 > 128 {
		c.SubnetMaskV6 = def.SubnetMaskV6
	}
	if c.TolerateNumIPv4 <= 0 {
		c.TolerateNumIPv4 = def.TolerateNumIPv4
	}
	if c.TolerateNumIPv6 <= 0 {
		c.TolerateNumIPv6 = def.TolerateNumIPv6
	}
	if c.CacheLifespanS <= 0 {
		c.CacheLifespanS = def.CacheLifespanS
	}
	if c.KeepHuntingTime <= 0 {
		c.KeepHuntingTime = def.KeepHuntingTime
	}
}

type MultiDialingResult struct {
	Ban            bool
	BanDurationMs  int64
	Rule           string
	Description    string
	StructuredData string
}

// MultiDialingBlocker detects multiple distinct peer IPs from the same subnet
// downloading the same torrent (multi-dialing / PCDN cluster behavior).
// It mirrors Java PeerBanHelper's MultiDialingBlocker (BAN_PERMISSIVE).
type MultiDialingBlocker struct {
	mu      sync.Mutex
	cfg     MultiDialingConfig
	cache   map[string]map[string]int64 // torrentID@subnet -> ip -> lastSeenMs
	hunting map[string]int64            // torrentID@subnet -> lastHuntMs
}

func NewMultiDialingBlocker(cfg MultiDialingConfig) *MultiDialingBlocker {
	cfg.FillDefaults()
	return &MultiDialingBlocker{
		cfg:     cfg,
		cache:   make(map[string]map[string]int64),
		hunting: make(map[string]int64),
	}
}

func (m *MultiDialingBlocker) UpdateConfig(cfg MultiDialingConfig) {
	cfg.FillDefaults()
	m.mu.Lock()
	changed := m.cfg != cfg
	m.cfg = cfg
	if !cfg.Enabled || changed {
		clear(m.cache)
		clear(m.hunting)
	}
	m.mu.Unlock()
}

// ForgetIP removes a manually unbanned IP from cached subnet counts and clears
// any hunting state for its subnet so it is not immediately re-banned on the next scan.
func (m *MultiDialingBlocker) ForgetIP(ip string) {
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return
	}
	addr = addr.Unmap()
	ipStr := addr.String()

	m.mu.Lock()
	defer m.mu.Unlock()

	maskLen := m.cfg.SubnetMaskV4
	if addr.Is6() {
		maskLen = m.cfg.SubnetMaskV6
	}
	subnetSuffix := "@" + netip.PrefixFrom(addr, maskLen).Masked().String()

	for key, ips := range m.cache {
		delete(ips, ipStr)
		if len(ips) == 0 {
			delete(m.cache, key)
		}
	}
	for key := range m.hunting {
		if strings.HasSuffix(key, subnetSuffix) {
			delete(m.hunting, key)
		}
	}
}

// Clear resets all multi-dialing cache and hunting entries.
func (m *MultiDialingBlocker) Clear() {
	m.mu.Lock()
	clear(m.cache)
	clear(m.hunting)
	m.mu.Unlock()
}

func (m *MultiDialingBlocker) Check(torrentID string, peer qbittorrent.Peer, now time.Time) MultiDialingResult {
	m.mu.Lock()
	defer m.mu.Unlock()

	cfg := m.cfg
	if !cfg.Enabled || peer.IsHandshaking() {
		return MultiDialingResult{}
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(peer.IP))
	if err != nil {
		return MultiDialingResult{}
	}
	addr = addr.Unmap()

	maskLen := cfg.SubnetMaskV4
	tolerate := cfg.TolerateNumIPv4
	if addr.Is6() {
		maskLen = cfg.SubnetMaskV6
		tolerate = cfg.TolerateNumIPv6
	}
	subnet := netip.PrefixFrom(addr, maskLen).Masked().String()
	key := torrentID + "@" + subnet
	nowMs := now.UnixMilli()
	cacheExpiryMs := nowMs - cfg.CacheLifespanS*1000

	ips := m.cache[key]
	if ips == nil {
		ips = make(map[string]int64)
		m.cache[key] = ips
	} else {
		for ip, seenAt := range ips {
			if seenAt < cacheExpiryMs {
				delete(ips, ip)
			}
		}
	}
	ipStr := addr.String()
	ips[ipStr] = nowMs

	if len(ips) > tolerate {
		if cfg.KeepHunting {
			m.hunting[key] = nowMs
		}
		return MultiDialingResult{
			Ban:           true,
			BanDurationMs: cfg.BanDurationMs,
			Rule:          "multi-dialing",
			Description:   fmt.Sprintf("Multi-dialing detected on subnet %s (%d IPs > %d)", subnet, len(ips), tolerate),
			StructuredData: mustJSON(map[string]any{
				"subnet":       subnet,
				"peerCount":    len(ips),
				"tolerateNum":  tolerate,
				"keepHunting":  false,
				"torrentIdent": torrentID,
			}),
		}
	}

	if cfg.KeepHunting {
		if lastHunt, ok := m.hunting[key]; ok {
			if nowMs-lastHunt <= cfg.KeepHuntingTime*1000 {
				m.hunting[key] = nowMs
				return MultiDialingResult{
					Ban:           true,
					BanDurationMs: cfg.BanDurationMs,
					Rule:          "multi-dialing-hunting",
					Description:   fmt.Sprintf("Multi-dialing keep-hunting triggered for subnet %s", subnet),
					StructuredData: mustJSON(map[string]any{
						"subnet":       subnet,
						"peerCount":    len(ips),
						"tolerateNum":  tolerate,
						"keepHunting":  true,
						"torrentIdent": torrentID,
					}),
				}
			}
			delete(m.hunting, key)
		}
	}

	return MultiDialingResult{}
}

// Cleanup prunes expired cache and hunting entries to bound memory usage.
func (m *MultiDialingBlocker) Cleanup(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()

	nowMs := now.UnixMilli()
	cacheExpiryMs := nowMs - m.cfg.CacheLifespanS*1000
	huntExpiryMs := nowMs - m.cfg.KeepHuntingTime*1000

	for key, ips := range m.cache {
		for ip, seenAt := range ips {
			if seenAt < cacheExpiryMs {
				delete(ips, ip)
			}
		}
		if len(ips) == 0 {
			delete(m.cache, key)
		}
	}
	for key, huntAt := range m.hunting {
		if huntAt < huntExpiryMs {
			delete(m.hunting, key)
		}
	}
}

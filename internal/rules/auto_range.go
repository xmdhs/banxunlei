package rules

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"strings"
)

// AutoRangeBanConfig mirrors PeerBanHelper's auto-range-ban module configuration.
// It supports backward-compatible JSON unmarshaling from legacy boolean values (true/false).
type AutoRangeBanConfig struct {
	Enabled       bool  `json:"Enabled"`
	BanDurationMs int64 `json:"BanDurationMs"`
	IPv4Prefix    int   `json:"IPv4Prefix"`
	IPv6Prefix    int   `json:"IPv6Prefix"`
}

func DefaultAutoRangeBanConfig() AutoRangeBanConfig {
	return AutoRangeBanConfig{
		Enabled:       true,
		BanDurationMs: 604_800_000, // 7 days
		IPv4Prefix:    30,
		IPv6Prefix:    48,
	}
}

func (c *AutoRangeBanConfig) FillDefaults() {
	def := DefaultAutoRangeBanConfig()
	if c.BanDurationMs <= 0 {
		c.BanDurationMs = def.BanDurationMs
	}
	if c.IPv4Prefix <= 0 || c.IPv4Prefix > 32 {
		c.IPv4Prefix = def.IPv4Prefix
	}
	if c.IPv6Prefix <= 0 || c.IPv6Prefix > 128 {
		c.IPv6Prefix = def.IPv6Prefix
	}
}

func (c *AutoRangeBanConfig) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil
	}
	var b bool
	if err := json.Unmarshal(data, &b); err == nil {
		*c = DefaultAutoRangeBanConfig()
		c.Enabled = b
		return nil
	}
	type alias AutoRangeBanConfig
	aux := alias(DefaultAutoRangeBanConfig())
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*c = AutoRangeBanConfig(aux)
	c.FillDefaults()
	return nil
}

func (c AutoRangeBanConfig) PrefixForIP(ip string) (netip.Prefix, error) {
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return netip.Prefix{}, err
	}
	addr = addr.Unmap()
	bits := c.IPv4Prefix
	if addr.Is6() {
		bits = c.IPv6Prefix
		if bits <= 0 || bits > 128 {
			bits = 48
		}
	} else if bits <= 0 || bits > 32 {
		bits = 30
	}
	return addr.Prefix(bits)
}

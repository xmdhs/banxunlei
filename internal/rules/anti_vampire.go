package rules

import (
	"strings"

	"github.com/xmdhs/banxunlei/qbittorrent"
)

// AntiVampireConfig mirrors PeerBanHelper's anti-vampire module configuration.
type AntiVampireConfig struct {
	Enabled       bool  `json:"Enabled"`
	BanDurationMs int64 `json:"BanDurationMs"`
	XunleiPreset  bool  `json:"XunleiPreset"`
}

func DefaultAntiVampireConfig() AntiVampireConfig {
	return AntiVampireConfig{
		Enabled:       true,
		BanDurationMs: 14_400_000, // 4 hours
		XunleiPreset:  true,
	}
}

func (c *AntiVampireConfig) FillDefaults() {
	def := DefaultAntiVampireConfig()
	if c.BanDurationMs <= 0 {
		c.BanDurationMs = def.BanDurationMs
	}
}

type AntiVampireResult struct {
	Ban            bool
	BanDurationMs  int64
	Rule           string
	Description    string
	StructuredData string
}

// CheckAntiVampire implements PeerBanHelper's AntiVampire Xunlei preset:
//   - Matches PeerID starting with "-xl" or ClientName starting with "xunlei" (case-insensitive).
//   - Xunlei 0019/0020 (peerId starts with "-xl0019"/"-xl0020" or clientName starting with "xunlei"
//     and containing "0019"/"0.0.1.9"/"0020"/"0.0.2.0") is only banned when the torrent is seeding;
//     other Xunlei versions are always banned.
func CheckAntiVampire(cfg AntiVampireConfig, torrent qbittorrent.TorrentsInfo, peer qbittorrent.Peer) AntiVampireResult {
	if !cfg.Enabled || !cfg.XunleiPreset {
		return AntiVampireResult{}
	}
	peerID := strings.ToLower(strings.TrimSpace(peer.PeerIdClient))
	client := strings.ToLower(strings.TrimSpace(peer.Client))

	isXunlei := false
	isPost0019 := false
	if strings.HasPrefix(peerID, "-xl") {
		isXunlei = true
		if strings.HasPrefix(peerID, "-xl0019") || strings.HasPrefix(peerID, "-xl0020") {
			isPost0019 = true
		}
	}
	if strings.HasPrefix(client, "xunlei") {
		isXunlei = true
		if strings.Contains(client, "0019") ||
			strings.Contains(client, "0.0.1.9") ||
			strings.Contains(client, "0020") ||
			strings.Contains(client, "0.0.2.0") {
			isPost0019 = true
		}
	}
	if !isXunlei {
		return AntiVampireResult{}
	}

	if isPost0019 {
		if !torrent.IsSeeding() {
			return AntiVampireResult{}
		}
		return AntiVampireResult{
			Ban:           true,
			BanDurationMs: cfg.BanDurationMs,
			Rule:          "anti-vampire-xunlei-seeding",
			Description:   "AntiVampire: Xunlei 0019/0020 client blocked on seeding torrent",
			StructuredData: mustJSON(map[string]any{
				"preset":     "xunlei",
				"post0019":   true,
				"seeding":    true,
				"peerId":     peer.PeerIdClient,
				"clientName": peer.Client,
			}),
		}
	}

	return AntiVampireResult{
		Ban:           true,
		BanDurationMs: cfg.BanDurationMs,
		Rule:          "anti-vampire-xunlei",
		Description:   "AntiVampire: legacy Xunlei client blocked",
		StructuredData: mustJSON(map[string]any{
			"preset":     "xunlei",
			"post0019":   false,
			"seeding":    torrent.IsSeeding(),
			"peerId":     peer.PeerIdClient,
			"clientName": peer.Client,
		}),
	}
}

package rules

import (
	"fmt"
	"net/netip"
	"strings"

	"github.com/xmdhs/banxunlei/qbittorrent"
)

type BuiltinHit struct {
	Rule        string
	Description string
}

// clientNameToPeerIDPrefix mirrors PeerBanHelper's scripts/name-id-verify.av mapping table.
var clientNameToPeerIDPrefix = []struct {
	clientPrefix string
	peerIDPrefix string
}{
	{"aria2explorer", "-ae"},
	{"bitcomet", "-bc"},
	{"transmission", "-tr"},
	{"qbittorrent", "-qb"},
	{"bitlord", "-bl"},
	{"bitwombat", "-bw"},
	{"deluge", "-de"},
	{"frostwire", "-fw"},
	{"gospeed", "-gp"},
	{"adm", "-ad"},
	{"bitspirit", "-sp"},
	{"aria2", "a2"},
	{"utorrentmac", "-um"},
	{"utorrent mac", "-um"},
	{"μtorrent", "-ut"},
	{"utorrent", "-ut"},
	{"tixati", "tix"},
	{"gopeed dev", "-gp"},
}

// CheckBuiltinScripts natively implements PeerBanHelper's 4 built-in Aviator scripts:
// 1. 2e0-61ff-fe.av
// 2. dot-1-ipv6-tr296.av
// 3. gopeed-random-peerid.av
// 4. name-id-verify.av
func CheckBuiltinScripts(p qbittorrent.Peer) (BuiltinHit, bool) {
	canonicalIP := strings.TrimSpace(p.IP)
	if addr, err := netip.ParseAddr(canonicalIP); err == nil {
		canonicalIP = addr.Unmap().String()
	}

	// 1. 2e0-61ff-fe.av
	if strings.Contains(strings.ToLower(canonicalIP), ":2e0:61ff:fe") {
		return BuiltinHit{
			Rule:        "2e0-61ff-fe",
			Description: "2e0:61ff:fe 特征段随机后缀 IPv6 识别",
		}, true
	}

	clientTrim := strings.TrimSpace(p.Client)
	peerIDTrim := strings.TrimSpace(p.PeerIdClient)

	// 2. dot-1-ipv6-tr296.av
	if clientTrim != "" && strings.Contains(p.Client, "Transmission 2.94") && strings.HasSuffix(canonicalIP, "::1") {
		return BuiltinHit{
			Rule:        "dot-1-ipv6-tr296",
			Description: "Transmission 2.94 (IPv6 ::1) 多拨伪装吸血",
		}, true
	}

	if clientTrim == "" || peerIDTrim == "" {
		return BuiltinHit{}, false
	}

	peerIDLower := strings.ToLower(p.PeerIdClient)
	clientLower := strings.ToLower(p.Client)

	// 3. gopeed-random-peerid.av
	if strings.Contains(clientLower, "gopeed dev") && !strings.HasPrefix(peerIDLower, "-gp") {
		return BuiltinHit{
			Rule:        "gopeed-random-peerid",
			Description: "Gopeed Dev 全随机 PeerID 检测",
		}, true
	}

	// 4. name-id-verify.av
	for _, entry := range clientNameToPeerIDPrefix {
		if strings.HasPrefix(clientLower, entry.clientPrefix) {
			if strings.HasPrefix(peerIDLower, entry.peerIDPrefix) {
				return BuiltinHit{}, false
			}
			return BuiltinHit{
				Rule:        "name-id-verify",
				Description: fmt.Sprintf("Peer reporting: PeerId=%s, ClientName=%s, expected prefix=%s", peerIDLower, clientLower, entry.peerIDPrefix),
			}, true
		}
	}

	return BuiltinHit{}, false
}

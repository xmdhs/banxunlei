package rules

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xmdhs/banxunlei/internal/store"
	"github.com/xmdhs/banxunlei/qbittorrent"
)

func TestStringRuleMatcherAndDefaults(t *testing.T) {
	// Rule: if input starts with -XL, then check CONTAINS "SAFE": hit->FALSE(skip), miss->TRUE(ban)
	r, err := ParseStringRule(`{"if":{"method":"STARTS_WITH","content":"-XL"},"method":"CONTAINS","content":"SAFE","hit":"FALSE","miss":"TRUE"}`)
	if err != nil {
		t.Fatalf("ParseStringRule failed: %v", err)
	}
	if got := r.Match("-XL0012-"); got != ActionBan {
		t.Fatalf("expected ActionBan for -XL0012-, got %v", got)
	}
	if got := r.Match("-XLSAFE-"); got != ActionSkip {
		t.Fatalf("expected ActionSkip for -XLSAFE-, got %v", got)
	}
	if got := r.Match("-qB4650-"); got != ActionNoAction {
		t.Fatalf("expected ActionNoAction when if condition misses, got %v", got)
	}

	if len(DefaultJavaPeerIDRules) != 16 {
		t.Fatalf("expected 16 Java default peer-id rules, got %d", len(DefaultJavaPeerIDRules))
	}
	if len(DefaultJavaClientNameRules) != 23 {
		t.Fatalf("expected 23 Java default client-name rules, got %d", len(DefaultJavaClientNameRules))
	}

	peerRules := ParseStringRules(DefaultJavaPeerIDRules)
	clientRules := ParseStringRules(DefaultJavaClientNameRules)

	if act, _ := MatchRuleList(peerRules, "-XL0012-"); act == ActionBan {
		t.Fatalf("legacy Go rule -xl should not be in DefaultJavaPeerIDRules")
	}
	if act, _ := MatchRuleList(clientRules, "XunLei 0012"); act == ActionBan {
		t.Fatalf("legacy Go rule xunlei should not be in DefaultJavaClientNameRules")
	}

	if act, _ := MatchRuleList(peerRules, "-SD0100-"); act != ActionBan {
		t.Fatalf("expected Java default peer-id rule to ban -SD0100-")
	}
	if act, _ := MatchRuleList(peerRules, "-qB4650-"); act == ActionBan {
		t.Fatalf("expected qBittorrent peer-id not to be banned")
	}
	if act, _ := MatchRuleList(clientRules, "Xfplay 9.0.1"); act != ActionBan {
		t.Fatalf("expected Java default client-name rule to ban Xfplay")
	}
	if act, _ := MatchRuleList(clientRules, "qBittorrent/4.6.5"); act == ActionBan {
		t.Fatalf("expected qBittorrent client name not to be banned")
	}
}

func TestBuiltinScripts(t *testing.T) {
	// 1. 2e0-61ff-fe
	if hit, ok := CheckBuiltinScripts(qbittorrent.Peer{IP: "2409:8a00::2e0:61ff:fe12:3456"}); !ok || hit.Rule != "2e0-61ff-fe" {
		t.Fatalf("expected 2e0-61ff-fe hit, got ok=%v hit=%+v", ok, hit)
	}
	// 2. dot-1-ipv6-tr296 (matches Java: Client contains "Transmission 2.94" + IPv6 ends with "::1")
	if hit, ok := CheckBuiltinScripts(qbittorrent.Peer{IP: "2001:db8::1", Client: "Transmission 2.94"}); !ok || hit.Rule != "dot-1-ipv6-tr296" {
		t.Fatalf("expected dot-1-ipv6-tr296 hit, got ok=%v hit=%+v", ok, hit)
	}
	// 3. gopeed-random-peerid
	if hit, ok := CheckBuiltinScripts(qbittorrent.Peer{Client: "Gopeed dev", PeerIdClient: "-XX9999-"}); !ok || hit.Rule != "gopeed-random-peerid" {
		t.Fatalf("expected gopeed-random-peerid hit, got ok=%v hit=%+v", ok, hit)
	}
	// 4. name-id-verify (Transmission client with qBittorrent peerID)
	if hit, ok := CheckBuiltinScripts(qbittorrent.Peer{Client: "Transmission 4.0.5", PeerIdClient: "-qB4650-"}); !ok || hit.Rule != "name-id-verify" {
		t.Fatalf("expected name-id-verify hit, got ok=%v hit=%+v", ok, hit)
	}
	// Normal peer should not trigger
	if hit, ok := CheckBuiltinScripts(qbittorrent.Peer{IP: "203.0.113.5", Client: "qBittorrent/4.6.5", PeerIdClient: "-qB4650-"}); ok {
		t.Fatalf("unexpected hit for legitimate qBittorrent peer: %+v", hit)
	}
}

func TestIPList(t *testing.T) {
	raw := `
# comment
10.20.30.0/24 # private block
2001:db8:abcd::/48 // v6 block
192.0.2.10 - 192.0.2.20 , 000 , emule range
`
	list := ParseIPList(raw)
	if list.Size() == 0 {
		t.Fatalf("expected non-empty IPList")
	}
	if c, ok := list.Match("10.20.30.99"); !ok || c == "" {
		t.Fatalf("expected 10.20.30.99 match, got ok=%v comment=%q", ok, c)
	}
	if _, ok := list.Match("2001:db8:abcd::1234"); !ok {
		t.Fatalf("expected IPv6 prefix match")
	}
	if c, ok := list.Match("192.0.2.15"); !ok || c != "emule range" {
		t.Fatalf("expected eMule range match, got ok=%v comment=%q", ok, c)
	}
	if _, ok := list.Match("198.51.100.1"); ok {
		t.Fatalf("unexpected match for unrelated IP")
	}
}

func TestProgressCheatBlocker(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "pcb_test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	cfg := DefaultPCBConfig()
	cfg.MinimumSize = 1024 * 1024 // 1 MiB for test
	cfg.MaxWaitDurationMs = 10_000
	pcb := NewProgressCheatBlocker(cfg, st)

	ctx := context.Background()
	torrent := qbittorrent.TorrentsInfo{
		Hash:      "abcdef1234567890",
		Name:      "test.iso",
		Size:      100 * 1024 * 1024, // 100 MiB
		TotalSize: 100 * 1024 * 1024,
	}
	now := time.Now()

	// Step 1: Peer reports 50% progress
	res := pcb.Check(ctx, torrent, qbittorrent.Peer{
		IP:           "198.51.100.20",
		Port:         51413,
		PeerIdClient: "-qB4650-",
		Client:       "qBittorrent/4.6.5",
		UpSpeed:      1024 * 1024,
		Uploaded:     10 * 1024 * 1024,
		Progress:     0.50,
	}, now)
	if res.Ban {
		t.Fatalf("should not ban on initial observation: %+v", res)
	}

	// Step 2: Peer rewinds progress from 50% to 10% (rewind = 40% > 7%) -> immediate ban
	res = pcb.Check(ctx, torrent, qbittorrent.Peer{
		IP:           "198.51.100.20",
		Port:         51413,
		PeerIdClient: "-qB4650-",
		Client:       "qBittorrent/4.6.5",
		UpSpeed:      1024 * 1024,
		Uploaded:     12 * 1024 * 1024,
		Progress:     0.10,
	}, now.Add(5*time.Second))
	if !res.Ban || res.Rule != "pcb-progress-rewind" {
		t.Fatalf("expected pcb-progress-rewind ban, got %+v", res)
	}

	// Step 3: Excessive upload (> 1.2 * 100 MiB = 120 MiB) on another peer -> immediate ban
	res = pcb.Check(ctx, torrent, qbittorrent.Peer{
		IP:           "198.51.100.21",
		Port:         51413,
		PeerIdClient: "-qB4650-",
		Client:       "qBittorrent/4.6.5",
		UpSpeed:      1024 * 1024,
		Uploaded:     160 * 1024 * 1024,
		Progress:     0.90,
	}, now)
	if !res.Ban || res.Rule != "pcb-excessive-download" {
		t.Fatalf("expected pcb-excessive-download ban, got %+v", res)
	}
}

func TestIPv6ExactRange(t *testing.T) {
	list := ParseIPList("2001:db8::1 - 2001:db8::2 , 0 , example")
	for ip, want := range map[string]bool{"2001:db8::": false, "2001:db8::1": true, "2001:db8::2": true, "2001:db8::3": false} {
		if _, ok := list.Match(ip); ok != want {
			t.Errorf("%s 匹配结果为 %v", ip, ok)
		}
	}
}

func TestPCBWindowResetAcrossBatches(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(filepath.Join(t.TempDir(), "pcb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	pcb := NewProgressCheatBlocker(DefaultPCBConfig(), st)
	now := time.Now()
	tor := qbittorrent.TorrentsInfo{Hash: "example", TotalSize: 100000000}
	p := qbittorrent.Peer{IP: "192.0.2.1", UpSpeed: 1000000}
	for _, s := range []struct {
		sec      int
		up       int64
		progress float64
		ban      bool
	}{{0, 30000000, 0.1, false}, {10, 30000000, 0.35, false}, {40, 60000000, 0.36, false}, {70, 60000000, 0.36, true}} {
		p.Uploaded = s.up
		p.Progress = s.progress
		batch, err := pcb.ForTorrent(ctx, tor, []qbittorrent.Peer{p})
		if err != nil {
			t.Fatal(err)
		}
		res := batch.Check(ctx, tor, p, now.Add(time.Duration(s.sec)*time.Second))
		if res.Ban != s.ban {
			t.Errorf("第 %d 秒封禁结果错误: %+v", s.sec, res)
		}
		var changes []store.PCBState
		for _, st := range batch.PendingStates() {
			changes = append(changes, st)
		}
		if err := st.UpsertPCBStates(ctx, changes); err != nil {
			t.Fatal(err)
		}
	}
}

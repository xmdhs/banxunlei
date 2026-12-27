package rules

import (
	"context"
	"encoding/json"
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
	cfg.FastPcbTestPercentage = 0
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
	pcbCfg := DefaultPCBConfig()
	pcbCfg.FastPcbTestPercentage = 0
	pcb := NewProgressCheatBlocker(pcbCfg, st)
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

func TestParseStringRuleShorthand(t *testing.T) {
	r, err := ParseStringRule("STARTS_WITH:-XL")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if r.Match("-XL0012-abc") != ActionBan || r.Match("-qB4650-") != ActionNoAction {
		t.Fatalf("unexpected match result for STARTS_WITH shorthand")
	}

	r2, err := ParseStringRule("CONTAINS:XunLei")
	if err != nil || r2.Match("XunLei 0.0.1.9") != ActionBan {
		t.Fatalf("unexpected CONTAINS shorthand result: err=%v", err)
	}

	r3, err := ParseStringRule("LENGTH:4-6")
	if err != nil || r3.Match("abcd") != ActionBan || r3.Match("ab") != ActionNoAction || r3.Match("abcdefg") != ActionNoAction {
		t.Fatalf("unexpected LENGTH shorthand result: err=%v", err)
	}

	if _, err := ParseStringRule("STARTS_WITH:"); err == nil {
		t.Fatalf("expected error for empty content shorthand")
	}
}

func TestAntiVampire(t *testing.T) {
	cfg := DefaultAntiVampireConfig()
	downloading := qbittorrent.TorrentsInfo{Hash: "t1", State: "downloading", Progress: 0.5}
	seeding := qbittorrent.TorrentsInfo{Hash: "t2", State: "uploading", Progress: 1.0}

	legacy := qbittorrent.Peer{PeerIdClient: "-XL0012-", Client: "XunLei 0.0.1.2"}
	if res := CheckAntiVampire(cfg, downloading, legacy); !res.Ban || res.Rule != "anti-vampire-xunlei" {
		t.Fatalf("legacy xunlei should be banned while downloading: %+v", res)
	}
	if res := CheckAntiVampire(cfg, seeding, legacy); !res.Ban {
		t.Fatalf("legacy xunlei should be banned while seeding: %+v", res)
	}

	post0019 := qbittorrent.Peer{PeerIdClient: "-XL0019-", Client: "XunLei 0.0.1.9"}
	if res := CheckAntiVampire(cfg, downloading, post0019); res.Ban {
		t.Fatalf("xunlei 0019 should NOT be banned while downloading: %+v", res)
	}
	if res := CheckAntiVampire(cfg, seeding, post0019); !res.Ban || res.Rule != "anti-vampire-xunlei-seeding" {
		t.Fatalf("xunlei 0019 should be banned while seeding: %+v", res)
	}

	normal := qbittorrent.Peer{PeerIdClient: "-qB4650-", Client: "qBittorrent/4.6.5"}
	if res := CheckAntiVampire(cfg, seeding, normal); res.Ban {
		t.Fatalf("normal client should not be banned: %+v", res)
	}

	// Legacy peerID with unrelated client name containing "0019" must still be treated as legacy Xunlei
	spoof := qbittorrent.Peer{PeerIdClient: "-XL0012-", Client: "Unknown 0019"}
	if res := CheckAntiVampire(cfg, downloading, spoof); !res.Ban || res.Rule != "anti-vampire-xunlei" {
		t.Fatalf("legacy peerID with non-xunlei client name containing 0019 should still ban while downloading: %+v", res)
	}
}

func TestMultiDialingBlocker(t *testing.T) {
	cfg := DefaultMultiDialingConfig()
	cfg.TolerateNumIPv4 = 2
	cfg.KeepHunting = true
	md := NewMultiDialingBlocker(cfg)
	now := time.Now()

	// Handshaking peer should be ignored
	if res := md.Check("tor1", qbittorrent.Peer{IP: "203.0.113.1", UpSpeed: 0, DlSpeed: 0}, now); res.Ban {
		t.Fatalf("handshaking peer should be ignored")
	}
	if res := md.Check("tor1", qbittorrent.Peer{IP: "203.0.113.1", UpSpeed: 100}, now); res.Ban {
		t.Fatalf("1st IP should not ban")
	}
	if res := md.Check("tor1", qbittorrent.Peer{IP: "203.0.113.2", UpSpeed: 100}, now); res.Ban {
		t.Fatalf("2nd IP should not ban")
	}
	if res := md.Check("tor1", qbittorrent.Peer{IP: "203.0.113.3", UpSpeed: 100}, now); !res.Ban || res.Rule != "multi-dialing" {
		t.Fatalf("3rd IP in same /24 should ban: %+v", res)
	}
	// KeepHunting should trigger even after cache expires
	later := now.Add(time.Duration(cfg.CacheLifespanS+60) * time.Second)
	if res := md.Check("tor1", qbittorrent.Peer{IP: "203.0.113.99", UpSpeed: 100}, later); !res.Ban || res.Rule != "multi-dialing-hunting" {
		t.Fatalf("keep-hunting should ban subsequent IP in hunted subnet: %+v", res)
	}

	// ForgetIP should clear unbanned IP and subnet hunting state
	md.ForgetIP("203.0.113.99")
	if res := md.Check("tor1", qbittorrent.Peer{IP: "203.0.113.99", UpSpeed: 100}, later.Add(time.Second)); res.Ban {
		t.Fatalf("forgotten IP should not be immediately re-banned: %+v", res)
	}

	// When KeepHunting is disabled, triggering multi-dialing must not populate hunting state
	cfgNoHunt := DefaultMultiDialingConfig()
	cfgNoHunt.TolerateNumIPv4 = 1
	cfgNoHunt.KeepHunting = false
	md2 := NewMultiDialingBlocker(cfgNoHunt)
	md2.Check("tor2", qbittorrent.Peer{IP: "198.51.100.1", UpSpeed: 100}, now)
	if res := md2.Check("tor2", qbittorrent.Peer{IP: "198.51.100.2", UpSpeed: 100}, now); !res.Ban {
		t.Fatalf("expected multi-dialing ban")
	}
	cfgNoHunt.KeepHunting = true
	md2.UpdateConfig(cfgNoHunt)
	if res := md2.Check("tor2", qbittorrent.Peer{IP: "198.51.100.3", UpSpeed: 100}, now.Add(time.Second)); res.Ban {
		t.Fatalf("enabling KeepHunting after reload should not hunt stale subnets: %+v", res)
	}
}

func TestIdleConnectionDosProtection(t *testing.T) {
	cfg := DefaultIdleConnectionConfig()
	cfg.Enabled = true
	cfg.MaxAllowedIdleTimeMs = 10_000
	cfg.IdleSpeedThreshold = 64
	ic := NewIdleConnectionProtector(cfg)

	seeding := qbittorrent.TorrentsInfo{Hash: "t1", State: "uploading", Progress: 1.0}
	downloading := qbittorrent.TorrentsInfo{Hash: "t2", State: "downloading", Progress: 0.5}
	now := time.Now()

	// Mode 0: downloading torrent with active flag 'd' should be exempt
	if res := ic.Check(downloading, qbittorrent.Peer{IP: "198.51.100.1", Port: 6881, Flags: "d"}, now); res.Ban {
		t.Fatalf("downloading peer with flag d should be exempt in mode 0")
	}

	// Seeding torrent with idle peer should ban after MaxAllowedIdleTimeMs
	p := qbittorrent.Peer{IP: "198.51.100.2", Port: 6881, UpSpeed: 10, DlSpeed: 0, Uploaded: 100, Progress: 0.2}
	if res := ic.Check(seeding, p, now); res.Ban {
		t.Fatalf("first observation should not ban")
	}
	if res := ic.Check(seeding, p, now.Add(5*time.Second)); res.Ban {
		t.Fatalf("5s idle should not ban yet")
	}
	if res := ic.Check(seeding, p, now.Add(11*time.Second)); !res.Ban || res.Rule != "idle-connection-dos" {
		t.Fatalf("11s idle should ban: %+v", res)
	}

	// SweepUnseen removes entry after > 5 consecutive misses
	p2 := qbittorrent.Peer{IP: "198.51.100.3", Port: 6881, UpSpeed: 0, DlSpeed: 0}
	ic.Check(seeding, p2, now)
	for range 6 {
		ic.SweepUnseen(map[string]struct{}{})
	}
	if res := ic.Check(seeding, p2, now.Add(20*time.Second)); res.Ban {
		t.Fatalf("swept entry should have been reset and not ban immediately")
	}

	// Becoming exempt via ProtectMode must clear stale idle timer
	pExempt := qbittorrent.Peer{IP: "198.51.100.4", Port: 6881, UpSpeed: 0, DlSpeed: 0, Flags: ""}
	ic.Check(downloading, pExempt, now)
	pExempt.Flags = "d"
	ic.Check(downloading, pExempt, now.Add(5*time.Second))
	pExempt.Flags = ""
	if res := ic.Check(downloading, pExempt, now.Add(20*time.Second)); res.Ban {
		t.Fatalf("stale idle timer should have been cleared while exempt: %+v", res)
	}

	// Counter reset on reconnect must restart idle tracking window
	pReconn := qbittorrent.Peer{IP: "198.51.100.5", Port: 6881, UpSpeed: 10, Uploaded: 5000, Progress: 0.2}
	ic.Check(seeding, pReconn, now)
	pReconn.Uploaded = 0
	if res := ic.Check(seeding, pReconn, now.Add(20*time.Second)); res.Ban {
		t.Fatalf("reconnected peer with reset counters should restart idle timer: %+v", res)
	}

	// Mode 0 seeding: lowercase 'u' (we choked an interested peer) must be exempt,
	// while uppercase 'U' (we unchoked it yet it stays idle) must still ban.
	pChoked := qbittorrent.Peer{IP: "198.51.100.6", Port: 6881, Flags: "u", UpSpeed: 0, DlSpeed: 0, Progress: 0.2}
	ic.Check(seeding, pChoked, now)
	if res := ic.Check(seeding, pChoked, now.Add(20*time.Second)); res.Ban {
		t.Fatalf("seeding peer choked by us (flag 'u') should be exempt in mode 0: %+v", res)
	}
	pUnchokedIdle := qbittorrent.Peer{IP: "198.51.100.7", Port: 6881, Flags: "U", UpSpeed: 0, DlSpeed: 0, Progress: 0.2}
	ic.Check(seeding, pUnchokedIdle, now)
	if res := ic.Check(seeding, pUnchokedIdle, now.Add(20*time.Second)); !res.Ban {
		t.Fatalf("seeding peer unchoked by us (flag 'U') but idle should ban")
	}

	// MinStatusChangePercentage (default 0.001 = 0.1% on 0..1 scale):
	// 0.0005 (0.05%) should NOT reset idle timer, while 0.002 (0.2%) SHOULD reset it.
	pTinyProg := qbittorrent.Peer{IP: "198.51.100.8", Port: 6881, UpSpeed: 0, DlSpeed: 0, Progress: 0.2000}
	ic.Check(seeding, pTinyProg, now)
	pTinyProg.Progress = 0.2005
	if res := ic.Check(seeding, pTinyProg, now.Add(20*time.Second)); !res.Ban {
		t.Fatalf("0.05%% progress change (< 0.1%% threshold) should not reset idle timer")
	}
	pEnoughProg := qbittorrent.Peer{IP: "198.51.100.9", Port: 6881, UpSpeed: 0, DlSpeed: 0, Progress: 0.2000}
	ic.Check(seeding, pEnoughProg, now)
	pEnoughProg.Progress = 0.2020
	if res := ic.Check(seeding, pEnoughProg, now.Add(20*time.Second)); res.Ban {
		t.Fatalf("0.2%% progress change (>= 0.1%% threshold) should reset idle timer: %+v", res)
	}
}

func TestAutoRangeBanConfigJSON(t *testing.T) {
	var c1 AutoRangeBanConfig
	if err := json.Unmarshal([]byte(`true`), &c1); err != nil || !c1.Enabled || c1.IPv4Prefix != 30 || c1.IPv6Prefix != 48 {
		t.Fatalf("legacy true unmarshal failed: %+v, err=%v", c1, err)
	}
	var c2 AutoRangeBanConfig
	if err := json.Unmarshal([]byte(`false`), &c2); err != nil || c2.Enabled {
		t.Fatalf("legacy false unmarshal failed: %+v, err=%v", c2, err)
	}
	var c3 AutoRangeBanConfig
	if err := json.Unmarshal([]byte(`{"Enabled":true,"IPv4Prefix":24,"IPv6Prefix":56,"BanDurationMs":3600000}`), &c3); err != nil {
		t.Fatalf("object unmarshal failed: %v", err)
	}
	if !c3.Enabled || c3.IPv4Prefix != 24 || c3.IPv6Prefix != 56 || c3.BanDurationMs != 3600000 {
		t.Fatalf("unexpected object config: %+v", c3)
	}
	c4 := DefaultAutoRangeBanConfig()
	if err := json.Unmarshal([]byte(`null`), &c4); err != nil || !c4.Enabled {
		t.Fatalf("null should preserve default config: %+v, err=%v", c4, err)
	}
}

func TestPCBFastTestAndAbnormalColdStart(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(filepath.Join(t.TempDir(), "pcb_new.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := DefaultPCBConfig()
	cfg.MaxWaitDurationMs = 10_000
	pcb := NewProgressCheatBlocker(cfg, st)
	now := time.Now()

	// 1. Fast PCB test triggers once at >= 10%, unreportable, short duration, persisted
	torSmall := qbittorrent.TorrentsInfo{Hash: "fast1", TotalSize: 100_000_000}
	pFast := qbittorrent.Peer{IP: "198.51.100.50", UpSpeed: 1000, Uploaded: 10_000_000, Progress: 0.5}
	res := pcb.Check(ctx, torSmall, pFast, now)
	if !res.Ban || res.Rule != "pcb-fast-test" || res.Reportable || res.BanDurationMs != cfg.FastPcbTestBlockDurationMs {
		t.Fatalf("expected fast pcb test ban, got %+v", res)
	}
	// Second check should NOT trigger fast pcb test again
	res2 := pcb.Check(ctx, torSmall, pFast, now.Add(20*time.Second))
	if res2.Ban {
		t.Fatalf("fast pcb test should only trigger once, got %+v", res2)
	}

	// 2. Abnormal cold start on 25 GiB torrent: threshold is max(25GiB*0.0006, 1GiB) = 1GiB
	torLarge := qbittorrent.TorrentsInfo{Hash: "cold1", TotalSize: 25 * 1024 * 1024 * 1024}
	pSmallUpload := qbittorrent.Peer{IP: "198.51.100.51", UpSpeed: 1000, Uploaded: 20 * 1024 * 1024, Progress: 0.0001}
	if r := pcb.Check(ctx, torLarge, pSmallUpload, now); r.Ban {
		t.Fatalf("20 MiB upload on 25 GiB torrent must not trigger cold start: %+v", r)
	}
	if r := pcb.Check(ctx, torLarge, pSmallUpload, now.Add(15*time.Second)); r.Ban {
		t.Fatalf("20 MiB upload on 25 GiB torrent must not trigger cold start after delay: %+v", r)
	}

	pCold := qbittorrent.Peer{IP: "2001:db8:cafe::1", UpSpeed: 1000, Uploaded: 1024 * 1024 * 1024, Progress: 0.0001}
	if r := pcb.Check(ctx, torLarge, pCold, now); r.Ban {
		t.Fatalf("cold start should wait for delay window first, got %+v", r)
	}
	if r := pcb.Check(ctx, torLarge, pCold, now.Add(11*time.Second)); !r.Ban || r.Rule != "pcb-abnormal-cold-start" || !r.Reportable {
		t.Fatalf("cold start should ban after delay window at >=1GiB, got %+v", r)
	}

	// Sibling IP in same /56 with small single-address upload must NOT trigger cold start via range upload
	pSibling := qbittorrent.Peer{IP: "2001:db8:cafe::2", UpSpeed: 1000, Uploaded: 20 * 1024 * 1024, Progress: 0.0001}
	if r := pcb.Check(ctx, torLarge, pSibling, now.Add(25*time.Second)); r.Ban {
		t.Fatalf("sibling IP with only 20MiB single-address upload must not trigger cold start: %+v", r)
	}

	// 3. RewindMaximumDifference == 0 disables rewind detection (aligned with Java PBH <= 0)
	cfgNoRewind := DefaultPCBConfig()
	cfgNoRewind.RewindMaximumDifference = 0
	cfgNoRewind.FastPcbTestPercentage = 0
	pcbNoRewind := NewProgressCheatBlocker(cfgNoRewind, st)
	torRewind := qbittorrent.TorrentsInfo{Hash: "norewind", TotalSize: 100_000_000}
	pcbNoRewind.Check(ctx, torRewind, qbittorrent.Peer{IP: "198.51.100.60", UpSpeed: 1000, Uploaded: 15_000_000, Progress: 0.5}, now)
	if r := pcbNoRewind.Check(ctx, torRewind, qbittorrent.Peer{IP: "198.51.100.60", UpSpeed: 1000, Uploaded: 16_000_000, Progress: 0.1}, now.Add(2*time.Second)); r.Ban {
		t.Fatalf("rewind check should be disabled when RewindMaximumDifference <= 0: %+v", r)
	}
}

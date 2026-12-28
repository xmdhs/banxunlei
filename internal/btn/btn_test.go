package btn

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xmdhs/banxunlei/internal/store"
)

func TestTorrentIdentifierOfficialVector(t *testing.T) {
	// Official BTN-Spec 2.0.1 test vector
	const infoHash = "a5b24a285c3533d80ce62181813640ac4a0e6ed7"
	const expected = "52fa13494a4571a951b46b1a04be19ab9d8089c3d3761956c99f5435e6f2c8ad"
	got := TorrentIdentifier(infoHash)
	if got != expected {
		t.Fatalf("TorrentIdentifier mismatch:\ngot:  %s\nwant: %s", got, expected)
	}
	// Case-insensitive check
	if gotUpper := TorrentIdentifier("A5B24A285C3533D80CE62181813640AC4A0E6ED7"); gotUpper != expected {
		t.Fatalf("TorrentIdentifier should normalize uppercase: got %s", gotUpper)
	}
}

func TestSolvePoW(t *testing.T) {
	challenge := []byte("btn-pow-test-challenge-12345")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	nonce, err := SolvePoW(ctx, challenge, 12, "SHA-256")
	if err != nil {
		t.Fatalf("SolvePoW failed: %v", err)
	}
	h := sha256.New()
	h.Write(challenge)
	h.Write(nonce)
	sum := h.Sum(nil)
	if !HasLeadingZeroBits(sum, 12) {
		t.Fatalf("PoW hash does not satisfy 12 leading zero bits: %x", sum)
	}
}

func TestBTNClientSyncAndSubmitBans(t *testing.T) {
	var (
		denyHits        atomic.Int32
		submittedBans   atomic.Int32
		submittedSwarms atomic.Int32
		gotGzip         atomic.Bool
		gotSwarmGzip    atomic.Bool
		banMu           sync.Mutex
		banModules      []string
	)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ping/config":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"min_protocol_version": 20,
				"max_protocol_version": 25,
				"ability": map[string]any{
					"ip_allowlist": map[string]any{
						"endpoint":             srv.URL + "/ping/allow",
						"interval":             60000,
						"random_initial_delay": 10,
					},
					"ip_denylist": map[string]any{
						"endpoint":             srv.URL + "/ping/deny",
						"interval":             60000,
						"random_initial_delay": 10,
					},
					"rule_peer_identity": map[string]any{
						"endpoint":             srv.URL + "/ping/rules",
						"interval":             60000,
						"random_initial_delay": 10,
					},
					"submit_bans": map[string]any{
						"endpoint":             srv.URL + "/ping/submit_bans",
						"interval":             100,
						"random_initial_delay": 10,
					},
					"submit_swarm": map[string]any{
						"endpoint":             srv.URL + "/ping/syncSwarm",
						"interval":             100,
						"random_initial_delay": 10,
					},
				},
			})
		case "/ping/allow":
			w.Header().Set("X-BTN-Rule-Version", "v1")
			_, _ = w.Write([]byte("1.2.3.4/32 # allow test\n"))
		case "/ping/deny":
			if denyHits.Add(1) > 1 && r.URL.Query().Get("rev") == "v2" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("X-BTN-Rule-Version", "v2")
			_, _ = w.Write([]byte("9.9.9.0/24 # deny test\n"))
		case "/ping/rules":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version": "r1",
				"peer_id": map[string][]string{
					"cloud-bad": {`{"method":"STARTS_WITH","content":"-BAD0"}`},
				},
			})
		case "/ping/submit_bans":
			if r.Header.Get("Content-Encoding") == "gzip" {
				gotGzip.Store(true)
			}
			gz, err := gzip.NewReader(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			defer gz.Close()
			raw, _ := io.ReadAll(gz)
			var payload struct {
				Bans []map[string]any `json:"bans"`
			}
			if err := json.Unmarshal(raw, &payload); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			submittedBans.Add(int32(len(payload.Bans)))
			banMu.Lock()
			for _, b := range payload.Bans {
				if m, ok := b["module"].(string); ok {
					banModules = append(banModules, m)
				}
			}
			banMu.Unlock()
			w.WriteHeader(http.StatusOK)
		case "/ping/syncSwarm":
			if r.Header.Get("Content-Encoding") == "gzip" {
				gotSwarmGzip.Store(true)
			}
			gz, err := gzip.NewReader(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			defer gz.Close()
			raw, _ := io.ReadAll(gz)
			var payload struct {
				Swarms []map[string]any `json:"swarms"`
			}
			if err := json.Unmarshal(raw, &payload); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			submittedSwarms.Add(int32(len(payload.Swarms)))
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "btn_test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	// Insert two reportable bans (public + private, including BTN denylist) and one non-reportable Manual ban
	_, err = st.InsertBan(ctx, store.BanRecord{
		BanAt:             time.Now().UnixMilli(),
		ExpireAt:          time.Now().Add(time.Hour).UnixMilli(),
		Reportable:        true,
		PeerIP:            "203.0.113.10",
		PeerPort:          12345,
		PeerID:            "-XL0012-",
		PeerClientName:    "Xunlei 0.0.1.2",
		TorrentHash:       "a5b24a285c3533d80ce62181813640ac4a0e6ed7",
		TorrentIdentifier: TorrentIdentifier("a5b24a285c3533d80ce62181813640ac4a0e6ed7"),
		Module:            "banxunlei.peer-id-blacklist",
		Rule:              "STARTS_WITH:-XL",
	})
	if err != nil {
		t.Fatalf("insert reportable ban #1: %v", err)
	}
	_, err = st.InsertBan(ctx, store.BanRecord{
		BanAt:             time.Now().UnixMilli(),
		ExpireAt:          time.Now().Add(time.Hour).UnixMilli(),
		Reportable:        true,
		TorrentIsPrivate:  true,
		PeerIP:            "9.9.9.9",
		PeerPort:          6881,
		TorrentHash:       "a5b24a285c3533d80ce62181813640ac4a0e6ed7",
		TorrentIdentifier: TorrentIdentifier("a5b24a285c3533d80ce62181813640ac4a0e6ed7"),
		Module:            "banxunlei.btn-ip-denylist",
		Rule:              "btn-ip-denylist",
	})
	if err != nil {
		t.Fatalf("insert reportable ban #2: %v", err)
	}
	_, err = st.InsertBan(ctx, store.BanRecord{
		BanAt:      time.Now().UnixMilli(),
		ExpireAt:   time.Now().Add(time.Hour).UnixMilli(),
		Reportable: false,
		PeerIP:     "198.51.100.9",
		Module:     "Manual",
		Rule:       "manual",
	})
	if err != nil {
		t.Fatalf("insert manual ban: %v", err)
	}
	if err := st.UpsertSwarmObservation(ctx, store.SwarmObservation{
		TorrentIdentifier:  TorrentIdentifier("a5b24a285c3533d80ce62181813640ac4a0e6ed7"),
		TorrentIsPrivate:   true,
		TorrentSize:        1048576,
		Downloader:         "dl-test",
		DownloaderProgress: 0.8,
		PeerIP:             "1.1.1.1",
		PeerPort:           51413,
		PeerID:             "-qB4600-",
		PeerClientName:     "qBittorrent/4.6.0",
		PeerProgress:       0.4,
		PeerLastFlags:      "D U",
		Uploaded:           4096,
		Downloaded:         2048,
		ObservedAt:         time.Now().UnixMilli(),
	}); err != nil {
		t.Fatalf("insert swarm observation: %v", err)
	}

	c, err := NewClient(ctx, Options{
		Enabled:    true,
		ConfigURL:  srv.URL + "/ping/config",
		AppID:      "test-app",
		AppSecret:  "test-secret",
		Submit:     true,
		AppVersion: "2.0.0-test",
	}, st)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	c.Start(ctx)
	defer c.Stop()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, allowOK := c.MatchAllow("1.2.3.4")
		_, denyOK := c.MatchDeny("9.9.9.42")
		_, _, pidOK := c.MatchPeerIdentity("-BAD0123-", "Foo", "8.8.8.8", 6881)
		if allowOK && denyOK && pidOK && submittedBans.Load() >= 2 && submittedSwarms.Load() >= 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if _, ok := c.MatchAllow("1.2.3.4"); !ok {
		t.Fatalf("expected 1.2.3.4 to match allowlist")
	}
	if _, ok := c.MatchDeny("9.9.9.42"); !ok {
		t.Fatalf("expected 9.9.9.42 to match denylist")
	}
	if ruleName, _, ok := c.MatchPeerIdentity("-BAD0123-", "Foo", "8.8.8.8", 6881); !ok || ruleName != "cloud-bad" {
		t.Fatalf("expected peer identity match cloud-bad, got ok=%v rule=%q", ok, ruleName)
	}
	denyPage := c.QueryCloudRules("deny", "9.9.9", 1, 10)
	if !denyPage.Enabled || denyPage.Total != 1 || len(denyPage.IPItems) != 1 || denyPage.IPItems[0].CIDR != "9.9.9.0/24" || denyPage.IPItems[0].Comment != "deny test" {
		t.Fatalf("unexpected deny cloud rules page: %+v", denyPage)
	}
	allowPage := c.QueryCloudRules("allow", "", 1, 10)
	if allowPage.Total != 1 || len(allowPage.IPItems) != 1 || allowPage.IPItems[0].CIDR != "1.2.3.4/32" {
		t.Fatalf("unexpected allow cloud rules page: %+v", allowPage)
	}
	pidPage := c.QueryCloudRules("peer_identity", "cloud-bad", 1, 10)
	if pidPage.Total != 1 || len(pidPage.RuleItems) != 1 || pidPage.RuleItems[0].Name != "cloud-bad" || pidPage.RuleItems[0].Method != "STARTS_WITH" {
		t.Fatalf("unexpected peer_identity cloud rules page: %+v", pidPage)
	}
	if !gotGzip.Load() {
		t.Fatalf("expected submit_bans to send gzip Content-Encoding")
	}
	if got := submittedBans.Load(); got != 2 {
		t.Fatalf("expected 2 reportable bans submitted (public + private, excluding Manual), got %d", got)
	}
	banMu.Lock()
	gotMods := append([]string(nil), banModules...)
	banMu.Unlock()
	if len(gotMods) != 2 ||
		gotMods[0] != "com.ghostchu.peerbanhelper.module.impl.rule.PeerIdBlacklist" ||
		gotMods[1] != "com.ghostchu.peerbanhelper.module.impl.rule.BtnNetworkOnline" {
		t.Fatalf("expected Java PBH module names in BTN payload, got %v", gotMods)
	}
	if !gotSwarmGzip.Load() {
		t.Fatalf("expected submit_swarm to send gzip Content-Encoding")
	}
	if got := submittedSwarms.Load(); got != 1 {
		t.Fatalf("expected exactly 1 swarm peer submitted, got %d", got)
	}

	// Wait briefly for in-memory history and store acks to finalize
	var rs ReportStatus
	for time.Now().Before(deadline) {
		rs = c.ReportStatus(ctx, "")
		if rs.TotalStored >= 2 && rs.Bans.PendingCount == 0 && rs.Swarm.PendingCount == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !rs.BTNEnabled || !rs.ConfigSuccess || !rs.SubmitBansEnabled || !rs.SubmitSwarmEnabled || !rs.Authenticated {
		t.Fatalf("unexpected report status flags: %+v", rs)
	}
	if !rs.Bans.Active || rs.Bans.SessionSent != 2 || rs.Bans.SessionBatches != 1 || rs.Bans.SessionFailures != 0 || rs.Bans.PendingCount != 0 || rs.Bans.Cursor == 0 {
		t.Fatalf("unexpected bans channel status: %+v", rs.Bans)
	}
	if !rs.Swarm.Active || rs.Swarm.SessionSent != 1 || rs.Swarm.SessionBatches != 1 || rs.Swarm.SessionFailures != 0 || rs.Swarm.PendingCount != 0 {
		t.Fatalf("unexpected swarm channel status: %+v", rs.Swarm)
	}
	if rs.TotalStored != 2 || len(rs.Records) != 2 {
		t.Fatalf("expected 2 in-memory report records, got total=%d len=%d", rs.TotalStored, len(rs.Records))
	}
	bansOnly := c.ReportStatus(ctx, "submit_bans")
	if len(bansOnly.Records) != 1 || bansOnly.Records[0].Type != "submit_bans" || !bansOnly.Records[0].Success || len(bansOnly.Records[0].Items) != 2 || bansOnly.Records[0].Items[0].PeerIP != "203.0.113.10" || bansOnly.Records[0].Items[1].Module != "com.ghostchu.peerbanhelper.module.impl.rule.BtnNetworkOnline" {
		t.Fatalf("unexpected submit_bans filtered records: %+v", bansOnly.Records)
	}
	swarmOnly := c.ReportStatus(ctx, "submit_swarm")
	if len(swarmOnly.Records) != 1 || swarmOnly.Records[0].Type != "submit_swarm" || !swarmOnly.Records[0].Success || len(swarmOnly.Records[0].Items) != 1 || swarmOnly.Records[0].Items[0].PeerIP != "1.1.1.1" {
		t.Fatalf("unexpected submit_swarm filtered records: %+v", swarmOnly.Records)
	}
}

func TestReportHistoryRingBuffer(t *testing.T) {
	h := NewReportHistory(3)
	manyItems := make([]ReportItemSummary, 60)
	for i := range manyItems {
		manyItems[i] = ReportItemSummary{PeerIP: fmt.Sprintf("10.0.0.%d", i+1), PeerPort: 6881}
	}
	h.Add(ReportRecord{Type: "submit_bans", Success: true, Count: 60, Items: manyItems, Message: "batch 1"})
	h.Add(ReportRecord{Type: "submit_swarm", Success: true, Count: 5, Message: "batch 2"})
	h.Add(ReportRecord{Type: "submit_bans", Success: false, Count: 2, Message: "HTTP 500"})
	h.Add(ReportRecord{Type: "submit_swarm", Success: true, Count: 7, Message: "batch 4"})
	h.Add(ReportRecord{Type: "submit_bans", Success: true, Count: 3, Message: "batch 5"})

	if h.Capacity() != 3 || h.Len() != 3 {
		t.Fatalf("expected capacity=3 len=3, got %d/%d", h.Capacity(), h.Len())
	}
	all := h.List("")
	if len(all) != 3 || all[0].ID != 5 || all[1].ID != 4 || all[2].ID != 3 {
		t.Fatalf("expected newest-first IDs [5,4,3], got %+v", all)
	}
	sent, batches, failures := h.Stats("submit_bans")
	if sent != 63 || batches != 3 || failures != 1 {
		t.Fatalf("unexpected submit_bans stats: sent=%d batches=%d failures=%d", sent, batches, failures)
	}
	sSent, sBatches, sFail := h.Stats("submit_swarm")
	if sSent != 12 || sBatches != 2 || sFail != 0 {
		t.Fatalf("unexpected submit_swarm stats: sent=%d batches=%d failures=%d", sSent, sBatches, sFail)
	}

	// Verify truncation of items per record
	h2 := NewReportHistory(2)
	h2.Add(ReportRecord{Type: "submit_bans", Success: true, Count: 60, Items: manyItems})
	got := h2.List("submit_bans")
	if len(got) != 1 || len(got[0].Items) != maxReportItemsPerRecord {
		t.Fatalf("expected items truncated to %d, got %d", maxReportItemsPerRecord, len(got[0].Items))
	}
}

func TestBTNClientReportFailureRecorded(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ping/config":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"min_protocol_version": 20,
				"max_protocol_version": 25,
				"ability": map[string]any{
					"submit_bans": map[string]any{
						"endpoint":             srv.URL + "/ping/submit_bans",
						"interval":             60000,
						"random_initial_delay": 10,
					},
				},
			})
		case "/ping/submit_bans":
			http.Error(w, "upstream failure", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "fail_test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := t.Context()
	if _, err := st.InsertBan(ctx, store.BanRecord{
		BanAt:      time.Now().UnixMilli(),
		ExpireAt:   time.Now().Add(time.Hour).UnixMilli(),
		Reportable: true,
		PeerIP:     "198.51.100.7",
		PeerPort:   6881,
		Module:     "banxunlei.peer-id-blacklist",
		Rule:       "STARTS_WITH:-XL",
	}); err != nil {
		t.Fatal(err)
	}

	c, err := NewClient(ctx, Options{
		Enabled:   true,
		ConfigURL: srv.URL + "/ping/config",
		Submit:    true,
	}, st)
	if err != nil {
		t.Fatal(err)
	}
	c.Start(ctx)
	defer c.Stop()

	deadline := time.Now().Add(5 * time.Second)
	var rs ReportStatus
	for time.Now().Before(deadline) {
		rs = c.ReportStatus(ctx, "submit_bans")
		if len(rs.Records) >= 1 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(rs.Records) == 0 {
		t.Fatalf("expected failed report record to be recorded")
	}
	rec := rs.Records[0]
	if rec.Success || rec.Count != 1 || rs.Bans.SessionFailures < 1 || rs.Bans.PendingCount != 1 {
		t.Fatalf("unexpected failure report state: rec=%+v bans=%+v", rec, rs.Bans)
	}
}

func TestDisabledIgnoresCachedRules(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, key := range []string{"ip_allowlist", "ip_permissivelist", "ip_denylist"} {
		if err := st.SetMeta(ctx, "btn."+key+".value", "192.0.2.5"); err != nil {
			t.Fatal(err)
		}
	}
	for _, enabled := range []bool{false, true} {
		c, err := NewClient(ctx, Options{Enabled: enabled}, st)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range []func(string) (string, bool){c.MatchDeny, c.MatchAllow, c.MatchPermissive} {
			if _, ok := match("192.0.2.5"); ok != enabled {
				t.Errorf("Enabled=%v 时缓存匹配结果为 %v", enabled, ok)
			}
		}
	}
}

func TestReconfigureKeepsNewAbilitiesAlive(t *testing.T) {
	var configs atomic.Int32
	beats := make(chan struct{}, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/heartbeat" {
			select {
			case beats <- struct{}{}:
			default:
			}
			fmt.Fprint(w, `{}`)
			return
		}
		if configs.Add(1) == 1 {
			fmt.Fprint(w, `{"min_protocol_version":1,"max_protocol_version":100,"ability":{"reconfigure":{"version":"v1","interval":10}}}`)
			return
		}
		fmt.Fprintf(w, `{"min_protocol_version":1,"max_protocol_version":100,"ability":{"reconfigure":{"version":"v2","interval":60000},"heartbeat":{"endpoint":"http://%s/heartbeat","interval":10}}}`, r.Host)
	}))
	defer srv.Close()
	ctx := t.Context()
	c, err := NewClient(ctx, Options{Enabled: true, ConfigURL: srv.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.Start(ctx)
	defer c.Stop()
	for range 2 {
		select {
		case <-beats:
		case <-time.After(3 * time.Second):
			t.Fatalf("重新协商后心跳停止: %+v", c.Status())
		}
	}
}

func TestBTNModuleNameMapping(t *testing.T) {
	cases := map[string]string{
		"banxunlei.peer-id-blacklist":      "com.ghostchu.peerbanhelper.module.impl.rule.PeerIdBlacklist",
		"banxunlei.client-name-blacklist":  "com.ghostchu.peerbanhelper.module.impl.rule.ClientNameBlacklist",
		"banxunlei.builtin-script":         "com.ghostchu.peerbanhelper.module.impl.rule.ExpressionRule",
		"banxunlei.progress-cheat-blocker": "com.ghostchu.peerbanhelper.module.impl.rule.ProgressCheatBlocker",
		"banxunlei.btn-peer-identity":      "com.ghostchu.peerbanhelper.module.impl.rule.BtnNetworkOnline",
		"banxunlei.btn-ip-denylist":        "com.ghostchu.peerbanhelper.module.impl.rule.BtnNetworkOnline",
		"banxunlei.external-ip-list":       "com.ghostchu.peerbanhelper.module.impl.rule.IPBlackRuleList",
		"banxunlei.auto-range-ban":         "com.ghostchu.peerbanhelper.module.impl.rule.AutoRangeBan",
		"banxunlei.anti-vampire":                 "com.ghostchu.peerbanhelper.module.impl.rule.AntiVampire",
		"banxunlei.multi-dialing-blocker":        "com.ghostchu.peerbanhelper.module.impl.rule.MultiDialingBlocker",
		"banxunlei.idle-connection-dos-protection": "com.ghostchu.peerbanhelper.module.impl.rule.IdleConnectionDosProtection",
		"custom.module":                    "custom.module",
	}
	for in, want := range cases {
		if got := btnModuleName(in); got != want {
			t.Errorf("btnModuleName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestForceIPv4HTTPClient(t *testing.T) {
	ctx := t.Context()

	// IPv4 server should succeed with ForceIPv4=true
	v4Ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp4: %v", err)
	}
	v4Srv := &httptest.Server{
		Listener: v4Ln,
		Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"min_protocol_version":20,"max_protocol_version":25,"ability":{}}`)
		})},
	}
	v4Srv.Start()
	defer v4Srv.Close()

	c, err := NewClient(ctx, Options{
		Enabled:   true,
		ConfigURL: v4Srv.URL,
		ForceIPv4: true,
	}, nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer c.Stop()

	if !c.Status().ForceIPv4 {
		t.Fatalf("expected Status().ForceIPv4=true")
	}
	if !c.configure(ctx) || !c.Status().ConfigSuccess {
		t.Fatalf("expected ForceIPv4 client to reach IPv4 server: %+v", c.Status())
	}

	// IPv6-only server should be rejected when ForceIPv4=true
	v6Ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	v6Srv := &httptest.Server{
		Listener: v6Ln,
		Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})},
	}
	v6Srv.Start()
	defer v6Srv.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v6Srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.httpClient.Do(req)
	if err == nil {
		resp.Body.Close()
		t.Fatalf("expected ForceIPv4 client to fail connecting to IPv6-only server %s", v6Srv.URL)
	}
}

package btn

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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
	// Insert one reportable ban and one non-reportable ban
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
		t.Fatalf("insert reportable ban: %v", err)
	}
	_, err = st.InsertBan(ctx, store.BanRecord{
		BanAt:      time.Now().UnixMilli(),
		ExpireAt:   time.Now().Add(time.Hour).UnixMilli(),
		Reportable: false,
		PeerIP:     "9.9.9.9",
		Module:     "banxunlei.btn-ip-denylist",
		Rule:       "btn-ip-denylist",
	})
	if err != nil {
		t.Fatalf("insert non-reportable ban: %v", err)
	}
	if err := st.UpsertSwarmObservation(ctx, store.SwarmObservation{
		TorrentIdentifier:  TorrentIdentifier("a5b24a285c3533d80ce62181813640ac4a0e6ed7"),
		TorrentIsPrivate:   false,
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
		Enabled:     true,
		ConfigURL:   srv.URL + "/ping/config",
		AppID:       "test-app",
		AppSecret:   "test-secret",
		Submit:      true,
		SubmitSwarm: true,
		AppVersion:  "2.0.0-test",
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
		if allowOK && denyOK && pidOK && submittedBans.Load() >= 1 && submittedSwarms.Load() >= 1 {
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
	if got := submittedBans.Load(); got != 1 {
		t.Fatalf("expected exactly 1 reportable ban submitted (anti-pollution), got %d", got)
	}
	if !gotSwarmGzip.Load() {
		t.Fatalf("expected submit_swarm to send gzip Content-Encoding")
	}
	if got := submittedSwarms.Load(); got != 1 {
		t.Fatalf("expected exactly 1 swarm peer submitted, got %d", got)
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

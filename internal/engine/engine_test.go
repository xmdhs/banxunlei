package engine

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xmdhs/banxunlei/internal/btn"
	"github.com/xmdhs/banxunlei/internal/rules"
	"github.com/xmdhs/banxunlei/internal/store"
	"github.com/xmdhs/banxunlei/qbittorrent"
)

type fakeQB struct {
	mu          sync.Mutex
	banned      []string
	bannedPeers []string
	peer        qbittorrent.Peer
	peers       map[string]qbittorrent.Peer
	upSpeed     *int64
	private     *bool
	failWrite   bool
	writes      int
	incWrites   int
}

func (f *fakeQB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	enc := json.NewEncoder(w)
	switch r.URL.Path {
	case "/api/v2/auth/login":
		w.Write([]byte("Ok."))
	case "/api/v2/app/preferences":
		enc.Encode(map[string]string{"banned_IPs": strings.Join(f.banned, "\n")})
	case "/api/v2/transfer/banPeers":
		f.incWrites++
		if f.failWrite {
			http.Error(w, "busy", 503)
			return
		}
		for _, entry := range strings.Split(r.FormValue("peers"), "|") {
			if entry == "" {
				continue
			}
			host, port, err := net.SplitHostPort(entry)
			if err != nil {
				http.Error(w, "bad peer", 400)
				return
			}
			// Mirror qBittorrent's PeerAddress::parse: silently ignore port 0 while returning HTTP 200.
			if port == "" || port == "0" {
				continue
			}
			f.bannedPeers = append(f.bannedPeers, entry)
			if !slices.Contains(f.banned, host) {
				f.banned = append(f.banned, host)
			}
		}
		slices.Sort(f.banned)
	case "/api/v2/app/setPreferences":
		f.writes++
		if f.failWrite {
			http.Error(w, "busy", 503)
			return
		}
		var data struct {
			IPs *string `json:"banned_IPs"`
		}
		if json.Unmarshal([]byte(r.FormValue("json")), &data) != nil || data.IPs == nil {
			http.Error(w, "bad request", 400)
			return
		}
		f.banned = strings.Fields(*data.IPs)
	case "/api/v2/torrents/info":
		if f.peer.IP == "" && len(f.peers) == 0 {
			w.Write([]byte("[]"))
			return
		}
		up := int64(100)
		if f.upSpeed != nil {
			up = *f.upSpeed
		}
		enc.Encode([]qbittorrent.TorrentsInfo{{Hash: "0123456789abcdef0123456789abcdef01234567", UpSpeed: up, TotalSize: 100000000, IsPrivate: f.private}})
	case "/api/v2/sync/torrentPeers":
		if len(f.peers) > 0 {
			enc.Encode(map[string]any{"peers": f.peers})
			return
		}
		enc.Encode(map[string]any{"peers": map[string]any{"peer": f.peer}})
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeQB) connect(t *testing.T) *qbittorrent.Qbit {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	q, err := qbittorrent.Login(t.Context(), srv.URL, *srv.Client(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func (f *fakeQB) check(t *testing.T, writes int, ips ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if writes != f.writes || !slices.Equal(ips, f.banned) {
		t.Fatalf("全量写入 %d 次，封禁 %v；预期 %d 次，封禁 %v", f.writes, f.banned, writes, ips)
	}
}

func testStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestFullSyncExpiryRetryAndReconnect(t *testing.T) {
	ctx := t.Context()
	st := testStore(t)
	const a, b, c, d, manual = "192.0.2.1", "192.0.2.2", "192.0.2.3", "192.0.2.4", "203.0.113.1"
	now := time.Now()
	for _, ip := range []string{a, b, c} {
		until := now.Add(time.Hour)
		if ip == a {
			until = now.Add(-time.Minute)
		}
		if _, err := st.InsertBan(ctx, store.BanRecord{PeerIP: ip, ExpireAt: until.UnixMilli()}); err != nil {
			t.Fatal(err)
		}
	}
	f := &fakeQB{banned: []string{a, b, c, manual}}
	q := f.connect(t)
	opts := Options{ClientNameBlacklist: []string{`{"method":"EQUALS","content":"Bad"}`}}
	e, err := New(ctx, st, nil, opts)
	if err != nil {
		t.Fatal(err)
	}
	scan := func() {
		t.Helper()
		if err := e.Scan(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	scan()
	scan()
	f.check(t, 1, b, c)
	f.mu.Lock()
	f.peer = qbittorrent.Peer{IP: d, Port: 6881, Client: "Bad"}
	f.failWrite = true
	f.mu.Unlock()
	if err := e.Scan(ctx, q); err == nil {
		t.Fatal("写入失败未返回错误")
	}
	f.mu.Lock()
	f.peer = qbittorrent.Peer{}
	f.failWrite = false
	f.mu.Unlock()
	scan()
	f.check(t, 2, b, c, d)
	if err := e.UnbanIP(ctx, q, b); err != nil {
		t.Fatal(err)
	}
	f.check(t, 3, c, d)
	q = f.connect(t)
	scan()
	f.check(t, 4, c, d)
	f.mu.Lock()
	f.failWrite = true
	f.mu.Unlock()
	if err := e.UnbanIP(ctx, q, c); err == nil {
		t.Fatal("解封失败未返回错误")
	}
	f.mu.Lock()
	f.failWrite = false
	f.mu.Unlock()
	e, err = New(ctx, st, nil, opts)
	if err != nil {
		t.Fatal(err)
	}
	scan()
	f.check(t, 6, d)
	if err := e.UnbanIP(ctx, q, d); err != nil {
		t.Fatal(err)
	}
	f.check(t, 7)
}

func TestRangeDoesNotRenew(t *testing.T) {
	ctx := t.Context()
	st := testStore(t)
	expiry := time.Now().Add(time.Hour).UnixMilli()
	if _, err := st.InsertBan(ctx, store.BanRecord{PeerIP: "192.0.2.1", ExpireAt: expiry}); err != nil {
		t.Fatal(err)
	}
	f := &fakeQB{peer: qbittorrent.Peer{IP: "192.0.2.2"}}
	q := f.connect(t)
	e, err := New(ctx, st, nil, Options{AutoRangeBan: rules.DefaultAutoRangeBanConfig()})
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Scan(ctx, q); err != nil {
		t.Fatal(err)
	}
	bans, err := st.ActiveBans(ctx, time.Now().UnixMilli())
	if err != nil || len(bans) != 2 || bans[1].Expires != expiry || bans[1].DirectUntil != 0 {
		t.Fatalf("派生封禁不应延长网段时间: %+v %v", bans, err)
	}
	if err = e.UnbanIP(ctx, q, "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.peer.IP = "192.0.2.3"
	f.mu.Unlock()
	if err = e.Scan(ctx, q); err != nil {
		t.Fatal(err)
	}
	f.check(t, 2, "192.0.2.2")
	if f.incWrites != 1 {
		t.Fatalf("expected 1 incremental write, got %d", f.incWrites)
	}
}

func TestReportingAlignedWithJavaPBH(t *testing.T) {
	ctx := t.Context()
	pub, priv := false, true
	zeroUp := int64(0)
	for _, tc := range []struct {
		name        string
		opts        btn.Options
		private     *bool
		upSpeed     *int64
		wantPrivate bool
	}{
		{"BTN禁用时仍记录本地可上报与Swarm", btn.Options{}, &pub, nil, false},
		{"BTN只读时仍记录本地可上报与Swarm", btn.Options{Enabled: true}, &pub, nil, false},
		{"公开种子", btn.Options{Enabled: true, Submit: true}, &pub, nil, false},
		{"私有种子", btn.Options{Enabled: true, Submit: true}, &priv, nil, true},
		{"未知私有状态按false处理", btn.Options{Enabled: true, Submit: true}, nil, nil, false},
		{"无上传速度的活跃种子同样扫描并上报", btn.Options{Enabled: true, Submit: true}, &pub, &zeroUp, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := testStore(t)
			client, err := btn.NewClient(ctx, tc.opts, st)
			if err != nil {
				t.Fatal(err)
			}
			e, err := New(ctx, st, client, Options{ClientNameBlacklist: []string{`{"method":"CONTAINS","content":"Bad"}`}, PCB: rules.DefaultPCBConfig()})
			if err != nil {
				t.Fatal(err)
			}
			f := &fakeQB{
				peer:    qbittorrent.Peer{IP: "192.0.2.5", Port: 6881, Client: "Bad", Downloaded: 4096},
				private: tc.private,
				upSpeed: tc.upSpeed,
			}
			if err = e.Scan(ctx, f.connect(t)); err != nil {
				t.Fatal(err)
			}
			bans, err := st.ReportableBans(ctx, 0, 10)
			if err != nil || len(bans) != 1 || bans[0].TorrentIsPrivate != tc.wantPrivate {
				t.Fatalf("可上报封禁: %+v, err=%v (wantPrivate=%v)", bans, err, tc.wantPrivate)
			}
			swarm, err := st.PendingSwarms(ctx, 10)
			if err != nil || len(swarm) != 1 || swarm[0].TorrentIsPrivate != tc.wantPrivate {
				t.Fatalf("可上报 Swarm: %+v, err=%v (wantPrivate=%v)", swarm, err, tc.wantPrivate)
			}
		})
	}
}

func TestAllAutomaticRuleModulesReportableAndNonBTFiltered(t *testing.T) {
	ctx := t.Context()
	st := testStore(t)
	// Seed cached BTN denylist & peer_identity rules to verify BTN-triggered bans are also reportable.
	if err := st.SetMeta(ctx, "btn.ip_denylist.value", "198.51.100.10/32 # cloud deny\n"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMeta(ctx, "btn.rule_peer_identity.value", `{"version":"r1","peer_id":{"cloud-id":["{\"method\":\"STARTS_WITH\",\"content\":\"-BAD0\"}"]}}`); err != nil {
		t.Fatal(err)
	}
	// Seed an existing direct ban in 203.0.113.0/24 so AutoRangeBan triggers on 203.0.113.2.
	if _, err := st.InsertBan(ctx, store.BanRecord{
		BanAt:      time.Now().UnixMilli(),
		ExpireAt:   time.Now().Add(time.Hour).UnixMilli(),
		Reportable: false,
		PeerIP:     "203.0.113.1",
		Module:     "Manual",
	}); err != nil {
		t.Fatal(err)
	}
	client, err := btn.NewClient(ctx, btn.Options{Enabled: true, Submit: true}, st)
	if err != nil {
		t.Fatal(err)
	}
	extSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("198.51.100.20/32 # ext\n"))
	}))
	defer extSrv.Close()

	e, err := New(ctx, st, client, Options{
		AutoRangeBan:       rules.DefaultAutoRangeBanConfig(),
		ExternalBanListURL: extSrv.URL,
		PCB:                rules.DefaultPCBConfig(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.UpdateExternalList(ctx, extSrv.Client()); err != nil {
		t.Fatal(err)
	}

	pub := false
	f := &fakeQB{
		private: &pub,
		peers: map[string]qbittorrent.Peer{
			"198.51.100.10:6881": {IP: "198.51.100.10", Port: 6881, Client: "Normal", Uploaded: 100},
			"198.51.100.11:6881": {IP: "198.51.100.11", Port: 6881, PeerIdClient: "-BAD0123-", Client: "Foo", Uploaded: 100},
			"198.51.100.20:6881": {IP: "198.51.100.20", Port: 6881, Client: "Normal", Uploaded: 100},
			"203.0.113.2:6881":   {IP: "203.0.113.2", Port: 6881, Client: "Normal", Uploaded: 100},
			"http-webseed:80":    {IP: "198.51.100.10", Port: 80, Connection: "HTTPS", Client: "WebSeed", Uploaded: 100},
			"example.onion:6881": {IP: "198.51.100.99", Port: 6881, Client: "Tor", Uploaded: 100},
			"example.i2p:6881":   {IP: "198.51.100.98", Port: 6881, Client: "I2P", Uploaded: 100},
		},
	}
	q := f.connect(t)
	if err := e.Scan(ctx, q); err != nil {
		t.Fatal(err)
	}
	// Manual ban remains non-reportable.
	if err := e.ManualBanIP(ctx, q, "198.51.100.30", "manual test", time.Hour); err != nil {
		t.Fatal(err)
	}

	bans, err := st.ReportableBans(ctx, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	gotMods := map[string]bool{}
	for _, b := range bans {
		gotMods[b.Module] = true
	}
	for _, want := range []string{
		"banxunlei.btn-ip-denylist",
		"banxunlei.btn-peer-identity",
		"banxunlei.external-ip-list",
		"banxunlei.auto-range-ban",
	} {
		if !gotMods[want] {
			t.Fatalf("expected module %s to be reportable, got modules=%v", want, gotMods)
		}
	}
	if gotMods["Manual"] || len(bans) != 4 {
		t.Fatalf("expected exactly 4 reportable automatic bans (excluding Manual), got %d modules=%v", len(bans), gotMods)
	}

	swarms, err := st.PendingSwarms(ctx, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(swarms) != 4 {
		t.Fatalf("expected 4 BT swarm peers (filtering HTTPS/.onion/.i2p), got %d: %+v", len(swarms), swarms)
	}
}

func TestIncrementalBanPeersUsedOnAddOnly(t *testing.T) {
	ctx := t.Context()
	st := testStore(t)
	f := &fakeQB{}
	q := f.connect(t)
	e, err := New(ctx, st, nil, Options{
		ClientNameBlacklist: []string{`{"method":"EQUALS","content":"Bad"}`},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Initial scan syncs empty ban list via full write #1.
	if err := e.Scan(ctx, q); err != nil {
		t.Fatal(err)
	}
	f.check(t, 1)

	// Pure addition of IPv4 peer uses incremental /transfer/banPeers (full writes stays 1).
	f.mu.Lock()
	f.peer = qbittorrent.Peer{IP: "192.0.2.10", Port: 6881, Client: "Bad"}
	f.mu.Unlock()
	if err := e.Scan(ctx, q); err != nil {
		t.Fatal(err)
	}
	f.check(t, 1, "192.0.2.10")
	if f.incWrites != 1 {
		t.Fatalf("expected 1 incremental write, got %d", f.incWrites)
	}
	if !slices.Equal(f.bannedPeers, []string{"192.0.2.10:6881"}) {
		t.Fatalf("expected actual peer port 6881, got %v", f.bannedPeers)
	}

	// Pure addition of IPv6 peer via ManualBanIP (no port) falls back to port 1.
	if err := e.ManualBanIP(ctx, q, "2001:db8::1", "manual", time.Hour); err != nil {
		t.Fatal(err)
	}
	f.check(t, 1, "192.0.2.10", "2001:db8::1")
	if f.incWrites != 2 {
		t.Fatalf("expected 2 incremental writes, got %d", f.incWrites)
	}
	if !slices.Equal(f.bannedPeers, []string{"192.0.2.10:6881", "[2001:db8::1]:1"}) {
		t.Fatalf("expected fallback port 1 for manual ban, got %v", f.bannedPeers)
	}

	// Unban falls back to full write #2.
	if err := e.UnbanIP(ctx, q, "192.0.2.10"); err != nil {
		t.Fatal(err)
	}
	f.check(t, 2, "2001:db8::1")
}

func TestAlreadyBannedPeerNotDuplicatedAndTriggersResync(t *testing.T) {
	ctx := t.Context()
	st := testStore(t)
	f := &fakeQB{peer: qbittorrent.Peer{IP: "192.0.2.20", Port: 51413, Client: "Bad"}}
	q := f.connect(t)
	e, err := New(ctx, st, nil, Options{
		ClientNameBlacklist: []string{`{"method":"EQUALS","content":"Bad"}`},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Scan #1 bans the peer once.
	if err := e.Scan(ctx, q); err != nil {
		t.Fatal(err)
	}
	f.check(t, 1, "192.0.2.20")

	// Simulate qBittorrent losing its banned_IPs while peer stays connected.
	f.mu.Lock()
	f.banned = nil
	f.mu.Unlock()

	// Scan #2 must NOT insert a duplicate ban record, and must self-heal via full resync.
	if err := e.Scan(ctx, q); err != nil {
		t.Fatal(err)
	}
	f.check(t, 2, "192.0.2.20")
	_, totalBans, _, err := st.CountStats(ctx, time.Now().UnixMilli(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if totalBans != 1 {
		t.Fatalf("expected exactly 1 ban record without duplicates, got %d", totalBans)
	}
}

func TestFastPCBTestDoesNotTriggerAutoRangeBan(t *testing.T) {
	ctx := t.Context()
	st := testStore(t)
	pcbCfg := rules.DefaultPCBConfig()
	pcbCfg.FastPcbTestPercentage = 0.1
	pcbCfg.FastPcbTestBlockDurationMs = 60_000

	f := &fakeQB{
		peers: map[string]qbittorrent.Peer{
			"192.0.2.1:6881": {IP: "192.0.2.1", Port: 6881, Client: "qBittorrent/4.6.5", UpSpeed: 1000, Uploaded: 15_000_000, Progress: 0.5},
		},
	}
	q := f.connect(t)
	e, err := New(ctx, st, nil, Options{
		AutoRangeBan: rules.DefaultAutoRangeBanConfig(),
		PCB:          pcbCfg,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Scan #1: 192.0.2.1 hits pcb-fast-test (unreportable disconnect probe)
	if err := e.Scan(ctx, q); err != nil {
		t.Fatal(err)
	}
	f.check(t, 1, "192.0.2.1")

	// Scan #2: neighbor 192.0.2.2 in the same /30 must NOT be banned by AutoRangeBan
	f.mu.Lock()
	f.peers = map[string]qbittorrent.Peer{
		"192.0.2.2:6881": {IP: "192.0.2.2", Port: 6881, Client: "qBittorrent/4.6.5", UpSpeed: 1000, Uploaded: 1_000_000, Progress: 0.5},
	}
	f.mu.Unlock()
	if err := e.Scan(ctx, q); err != nil {
		t.Fatal(err)
	}
	f.check(t, 1, "192.0.2.1")

	reportable, err := st.ReportableBans(ctx, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(reportable) != 0 {
		t.Fatalf("expected 0 reportable bans from fast PCB test, got %+v", reportable)
	}
}

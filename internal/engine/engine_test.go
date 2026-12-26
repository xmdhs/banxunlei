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
		if f.peer.IP == "" {
			w.Write([]byte("[]"))
			return
		}
		enc.Encode([]qbittorrent.TorrentsInfo{{Hash: "0123456789abcdef0123456789abcdef01234567", UpSpeed: 100, TotalSize: 100000000, IsPrivate: f.private}})
	case "/api/v2/sync/torrentPeers":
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
	e, err := New(ctx, st, nil, Options{AutoRangeBan: true})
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

func TestReportingConsentAtObservation(t *testing.T) {
	ctx := t.Context()
	pub, priv := false, true
	for _, tc := range []struct {
		name        string
		opts        btn.Options
		private     *bool
		bans, swarm int
	}{
		{"禁用", btn.Options{}, &pub, 0, 0},
		{"只读", btn.Options{Enabled: true}, &pub, 0, 0},
		{"只上报封禁", btn.Options{Enabled: true, Submit: true}, &pub, 1, 0},
		{"公有种子", btn.Options{Enabled: true, Submit: true, SubmitSwarm: true}, &pub, 1, 1},
		{"私有种子", btn.Options{Enabled: true, Submit: true, SubmitSwarm: true}, &priv, 0, 0},
		{"未知类型", btn.Options{Enabled: true, Submit: true, SubmitSwarm: true, SubmitPrivate: true}, nil, 0, 0},
		{"允许私有种子", btn.Options{Enabled: true, Submit: true, SubmitSwarm: true, SubmitPrivate: true}, &priv, 1, 1},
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
			f := &fakeQB{peer: qbittorrent.Peer{IP: "192.0.2.5", Client: "Bad"}, private: tc.private}
			if err = e.Scan(ctx, f.connect(t)); err != nil {
				t.Fatal(err)
			}
			bans, err := st.ReportableBans(ctx, 0, 10, true)
			if err != nil || len(bans) != tc.bans {
				t.Fatalf("可上报封禁: %d, %v", len(bans), err)
			}
			swarm, err := st.PendingSwarms(ctx, 10, true)
			if err != nil || len(swarm) != tc.swarm {
				t.Fatalf("可上报 Swarm: %d, %v", len(swarm), err)
			}
		})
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

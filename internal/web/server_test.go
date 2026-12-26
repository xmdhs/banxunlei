package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xmdhs/banxunlei/internal/store"
)

func TestAuthAndOverview(t *testing.T) {
	srv := NewServer("127.0.0.1:0", "secret-token", nil, Hooks{
		GetOverview: func(ctx context.Context) (OverviewData, error) {
			return OverviewData{ActiveIPs: 3, TotalBans: 10, TodayBans: 2, ActiveTorrents: 1, ActivePeers: 4}, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rec = httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestExtendedWebUIEndpoints(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	now := time.Now().UnixMilli()
	_, err = st.InsertBan(ctx, store.BanRecord{
		BanAt:          now,
		ExpireAt:       now + int64(time.Hour/time.Millisecond),
		PeerIP:         "8.8.8.8",
		PeerPort:       51413,
		PeerID:         "-XL0012-",
		PeerClientName: "XunLei 0012",
		PeerProgress:   0.25,
		ToPeerTraffic:  102400,
		TorrentHash:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		TorrentName:    "Ubuntu ISO",
		Module:         "PeerIDBlacklist",
		Rule:           "STARTS_WITH:-xl",
		Description:    "matched",
		StructuredData: `{"rule":"STARTS_WITH:-xl"}`,
	})
	if err != nil {
		t.Fatalf("insert ban: %v", err)
	}

	var manualBannedIP string
	var cleared bool
	srv := NewServer("127.0.0.1:0", "tok", st, Hooks{
		GetOverview: func(ctx context.Context) (OverviewData, error) {
			return OverviewData{ActiveIPs: 1, TotalBans: 1, TodayBans: 1}, nil
		},
		GetActiveTorrents: func() any {
			return map[string]any{"total_torrents": 1, "total_peers": 2, "torrents": []any{}}
		},
		GetRules: func() any {
			return map[string]any{"use_java_defaults": true}
		},
		ManualBanIP: func(ctx context.Context, ip, reason string, duration time.Duration) error {
			manualBannedIP = ip
			return nil
		},
		UnbanAll: func(ctx context.Context) (int64, error) {
			cleared = true
			return st.MarkAllUnbanned(ctx, time.Now().UnixMilli())
		},
	})

	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Authorization", "Bearer tok")
		rec := httptest.NewRecorder()
		srv.srv.Handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Active torrents, rules & BTN cloud rules
	if rec := doReq(http.MethodGet, "/api/torrents/active", nil); rec.Code != http.StatusOK {
		t.Fatalf("active torrents status=%d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/api/rules", nil); rec.Code != http.StatusOK {
		t.Fatalf("rules status=%d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/api/btn/rules?category=deny&page=1&pageSize=20", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"category":"deny"`) {
		t.Fatalf("btn rules status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodGet, "/api/btn/report-status", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"records":[]`) {
		t.Fatalf("btn report-status status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. Filtered bans
	rec := doReq(http.MethodGet, "/api/bans?active=1&module=PeerIDBlacklist&sort=to_peer_traffic&order=desc", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "8.8.8.8") {
		t.Fatalf("filtered bans status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 3. Torrent stats, IP ranks, Charts, IP history
	for _, ep := range []string{
		"/api/stats/torrents",
		"/api/stats/ranks",
		"/api/stats/charts?days=7",
		"/api/ip/history?ip=8.8.8.8",
	} {
		rec = doReq(http.MethodGet, ep, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", ep, rec.Code, rec.Body.String())
		}
	}

	// 4. Manual ban & clear
	rec = doReq(http.MethodPost, "/api/bans/manual", map[string]any{"ip": "1.2.3.4", "hours": 6, "reason": "test"})
	if rec.Code != http.StatusOK || manualBannedIP != "1.2.3.4" {
		t.Fatalf("manual ban status=%d ip=%q", rec.Code, manualBannedIP)
	}
	rec = doReq(http.MethodPost, "/api/bans/clear", nil)
	if rec.Code != http.StatusOK || !cleared {
		t.Fatalf("clear bans status=%d cleared=%v", rec.Code, cleared)
	}

	// 5. Embedded static UI (light mode check)
	req := httptest.NewRequest(http.MethodGet, "/style.css", nil)
	rec = httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "#f5f7fa") {
		t.Fatalf("expected light style.css, status=%d", rec.Code)
	}
}

func TestSubPathDeployment(t *testing.T) {
	srv := NewServerWithBasePath("127.0.0.1:0", "tok", "banxunlei/", nil, Hooks{
		GetOverview: func(ctx context.Context) (OverviewData, error) {
			return OverviewData{ActiveIPs: 2}, nil
		},
	})

	// 1. /banxunlei redirects to /banxunlei/
	req := httptest.NewRequest(http.MethodGet, "/banxunlei", nil)
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/banxunlei/" {
		t.Fatalf("expected 301 -> /banxunlei/, got %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	// 2. /banxunlei/ serves index.html with relative assets
	req = httptest.NewRequest(http.MethodGet, "/banxunlei/", nil)
	rec = httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `href="style.css"`) || !strings.Contains(rec.Body.String(), `src="js/app.js"`) {
		t.Fatalf("unexpected sub-path index status=%d", rec.Code)
	}

	// 3. /banxunlei/api/overview works with token
	req = httptest.NewRequest(http.MethodGet, "/banxunlei/api/overview", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"active_ips":2`) {
		t.Fatalf("unexpected sub-path api status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 4. Root /api/overview is not exposed when BasePath is set
	req = httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 at root when BasePath is set, got %d", rec.Code)
	}
}

func TestGeoIPBiliResolver(t *testing.T) {
	calls := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		ip := r.URL.Query().Get("ip")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"addr":     ip,
				"country":  "美国",
				"province": "纽约州",
				"city":     "纽约",
				"isp":      "akamai.com",
			},
		})
	}))
	defer ts.Close()

	resolver := NewGeoIPResolver(ts.URL)
	// Private IP skips upstream
	priv := resolver.Lookup(context.Background(), "192.168.1.10")
	if !priv.Private || calls != 0 {
		t.Fatalf("expected private ip without upstream call, got %+v calls=%d", priv, calls)
	}
	// Public IP hits upstream once and caches
	info1 := resolver.Lookup(context.Background(), "172.225.7.7")
	info2 := resolver.Lookup(context.Background(), "172.225.7.7")
	if info1.Country != "美国" || info1.Region != "纽约州" || info1.ISP != "akamai.com" {
		t.Fatalf("unexpected geoip: %+v", info1)
	}
	if info2.Country != "美国" || calls != 1 {
		t.Fatalf("expected cached result with calls=1, got calls=%d", calls)
	}
}

func TestStaticVendorLitAndSecurityHeaders(t *testing.T) {
	srv := NewServer("127.0.0.1:0", "tok", nil, Hooks{})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /, got %d", rec.Code)
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("expected strict CSP header, got %q", csp)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options nosniff, got %q", rec.Header().Get("X-Content-Type-Options"))
	}
	if !strings.Contains(rec.Body.String(), `<bxl-app></bxl-app>`) || !strings.Contains(rec.Body.String(), `src="js/app.js"`) {
		t.Fatalf("expected index.html to mount bxl-app via js/app.js")
	}

	req = httptest.NewRequest(http.MethodGet, "/vendor/lit.min.js", nil)
	rec = httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /vendor/lit.min.js, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "LitElement") {
		t.Fatalf("expected lit.min.js to export LitElement")
	}

	req = httptest.NewRequest(http.MethodGet, "/js/pages/btn-rules.js", nil)
	rec = httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /js/pages/btn-rules.js, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/js/pages/btn-report.js", nil)
	rec = httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "bxl-btn-report") {
		t.Fatalf("expected 200 for /js/pages/btn-report.js, got %d", rec.Code)
	}
}

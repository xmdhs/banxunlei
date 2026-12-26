package web

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xmdhs/banxunlei/internal/btn"
	"github.com/xmdhs/banxunlei/internal/store"
)

//go:embed ui
var uiFS embed.FS

type OverviewData struct {
	ActiveIPs      int64             `json:"active_ips"`
	TotalBans      int64             `json:"total_bans"`
	TodayBans      int64             `json:"today_bans"`
	ExternalRules  int64             `json:"external_rules"`
	ActiveTorrents int               `json:"active_torrents"`
	ActivePeers    int               `json:"active_peers"`
	LastScanAt     int64             `json:"last_scan_at"`
	LastScanError  string            `json:"last_scan_error"`
	QBConnected    bool              `json:"qb_connected"`
	QBRoot         string            `json:"qb_root"`
	Modules        []string          `json:"modules"`
	BTN            btn.NetworkStatus `json:"btn"`
}

type Hooks struct {
	GetOverview       func(ctx context.Context) (OverviewData, error)
	GetActiveTorrents func() any
	GetRules          func() any
	GetBTNClient      func() *btn.Client
	ManualBanIP       func(ctx context.Context, ip, reason string, duration time.Duration) error
	UnbanIP           func(ctx context.Context, ip string) error
	UnbanAll          func(ctx context.Context) (int64, error)
	GetConfig         func() (any, error)
	UpdateConfig      func(ctx context.Context, raw json.RawMessage) error
}

type Server struct {
	store *store.Store
	hooks Hooks
	geoip *GeoIPResolver

	mu    sync.RWMutex
	token string
	srv   *http.Server
}

// NormalizeBasePath normalizes a WebUI sub-path prefix (e.g. "banxunlei/" -> "/banxunlei", "/" -> "").
func NormalizeBasePath(raw string) string {
	p := strings.TrimSpace(raw)
	p = strings.Trim(p, "/")
	if p == "" {
		return ""
	}
	return "/" + p
}

func NewServer(listen, token string, st *store.Store, hooks Hooks) *Server {
	return NewServerWithBasePath(listen, token, "", st, hooks)
}

func NewServerWithBasePath(listen, token, basePath string, st *store.Store, hooks Hooks) *Server {
	s := &Server{
		store: st,
		hooks: hooks,
		geoip: NewGeoIPResolver(""),
		token: token,
	}
	mux := http.NewServeMux()

	// Public health check
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// Authenticated API endpoints
	mux.Handle("GET /api/overview", s.auth(http.HandlerFunc(s.handleOverview)))
	mux.Handle("GET /api/torrents/active", s.auth(http.HandlerFunc(s.handleActiveTorrents)))
	mux.Handle("GET /api/rules", s.auth(http.HandlerFunc(s.handleRules)))

	mux.Handle("GET /api/bans", s.auth(http.HandlerFunc(s.handleListBans)))
	mux.Handle("POST /api/bans/manual", s.auth(http.HandlerFunc(s.handleManualBan)))
	mux.Handle("POST /api/bans/unban", s.auth(http.HandlerFunc(s.handleUnban)))
	mux.Handle("POST /api/bans/clear", s.auth(http.HandlerFunc(s.handleClearBans)))

	mux.Handle("GET /api/stats/torrents", s.auth(http.HandlerFunc(s.handleTorrentStats)))
	mux.Handle("GET /api/stats/ranks", s.auth(http.HandlerFunc(s.handleIPRanks)))
	mux.Handle("GET /api/stats/charts", s.auth(http.HandlerFunc(s.handleChartStats)))
	mux.Handle("GET /api/ip/history", s.auth(http.HandlerFunc(s.handleIPHistory)))
	mux.Handle("GET /api/geoip", s.auth(http.HandlerFunc(s.handleGeoIP)))
	mux.Handle("POST /api/geoip/batch", s.auth(http.HandlerFunc(s.handleGeoIPBatch)))

	mux.Handle("GET /api/btn/status", s.auth(http.HandlerFunc(s.handleBTNStatus)))
	mux.Handle("GET /api/btn/report-status", s.auth(http.HandlerFunc(s.handleBTNReportStatus)))
	mux.Handle("GET /api/btn/rules", s.auth(http.HandlerFunc(s.handleBTNRules)))
	mux.Handle("GET /api/btn/ip", s.auth(http.HandlerFunc(s.handleBTNQueryIP)))
	mux.Handle("GET /api/btn/lookup", s.auth(http.HandlerFunc(s.handleBTNLookup)))
	mux.Handle("GET /api/btn/comments", s.auth(http.HandlerFunc(s.handleBTNListComments)))
	mux.Handle("POST /api/btn/comments", s.auth(http.HandlerFunc(s.handleBTNCreateComment)))
	mux.Handle("PUT /api/btn/comments/{id}", s.auth(http.HandlerFunc(s.handleBTNUpdateComment)))
	mux.Handle("DELETE /api/btn/comments/{id}", s.auth(http.HandlerFunc(s.handleBTNDeleteComment)))
	mux.Handle("POST /api/btn/comment-counts", s.auth(http.HandlerFunc(s.handleBTNCommentCounts)))

	mux.Handle("GET /api/config", s.auth(http.HandlerFunc(s.handleGetConfig)))
	mux.Handle("PUT /api/config", s.auth(http.HandlerFunc(s.handleUpdateConfig)))

	// Static embedded WebUI with strict CSP & security headers
	sub, _ := fs.Sub(uiFS, "ui")
	fileSrv := http.FileServer(http.FS(sub))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		fileSrv.ServeHTTP(w, r)
	}))

	var handler http.Handler = mux
	if bp := NormalizeBasePath(basePath); bp != "" {
		rootMux := http.NewServeMux()
		redirect := func(w http.ResponseWriter, r *http.Request) {
			target := bp + "/"
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusMovedPermanently)
		}
		rootMux.HandleFunc("GET "+bp, redirect)
		rootMux.HandleFunc("HEAD "+bp, redirect)
		rootMux.Handle(bp+"/", http.StripPrefix(bp, mux))
		handler = rootMux
	}

	s.srv = &http.Server{
		Addr:              listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s
}

func (s *Server) SetToken(token string) {
	s.mu.Lock()
	s.token = token
	s.mu.Unlock()
}

func (s *Server) Start() error {
	return s.srv.ListenAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	if s.srv == nil {
		return nil
	}
	return s.srv.Shutdown(ctx)
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.RLock()
		tok := s.token
		s.mu.RUnlock()
		header := r.Header.Get("Authorization")
		got, bearer := strings.CutPrefix(header, "Bearer ")
		if !bearer || strings.TrimSpace(tok) == "" || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got)), []byte(tok)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	if s.hooks.GetOverview == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "overview unavailable"})
		return
	}
	data, err := s.hooks.GetOverview(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if data.Modules == nil && s.store != nil {
		if mods, err := s.store.ListDistinctModules(r.Context()); err == nil {
			data.Modules = mods
		}
	}
	if data.Modules == nil {
		data.Modules = []string{}
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handleActiveTorrents(w http.ResponseWriter, r *http.Request) {
	if s.hooks.GetActiveTorrents == nil {
		writeJSON(w, http.StatusOK, map[string]any{"updated_at": 0, "total_torrents": 0, "total_peers": 0, "torrents": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, s.hooks.GetActiveTorrents())
}

func (s *Server) handleRules(w http.ResponseWriter, r *http.Request) {
	if s.hooks.GetRules == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "rules unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, s.hooks.GetRules())
}

func (s *Server) handleListBans(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	activeOnly := q.Get("active") == "true" || q.Get("active") == "1"
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	sortDesc := strings.ToLower(q.Get("order")) != "asc"
	items, total, err := s.store.QueryBansFiltered(r.Context(), store.BanFilter{
		ActiveOnly:  activeOnly,
		Search:      q.Get("q"),
		Module:      q.Get("module"),
		TorrentHash: q.Get("torrent"),
		SortBy:      q.Get("sort"),
		SortDesc:    sortDesc,
		Page:        page,
		PageSize:    pageSize,
		NowMs:       time.Now().UnixMilli(),
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if items == nil {
		items = []store.BanRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":    items,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	})
}

func (s *Server) handleManualBan(w http.ResponseWriter, r *http.Request) {
	if s.hooks.ManualBanIP == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "manual ban unavailable"})
		return
	}
	var body struct {
		IP     string  `json:"ip"`
		Hours  float64 `json:"hours"`
		Reason string  `json:"reason"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if strings.TrimSpace(body.IP) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ip is required"})
		return
	}
	var dur time.Duration
	if body.Hours > 0 {
		dur = time.Duration(body.Hours * float64(time.Hour))
	}
	if err := s.hooks.ManualBanIP(r.Context(), body.IP, body.Reason, dur); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ip": strings.TrimSpace(body.IP)})
}

func (s *Server) handleUnban(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IP string `json:"ip"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if strings.TrimSpace(body.IP) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ip is required"})
		return
	}
	if err := s.hooks.UnbanIP(r.Context(), body.IP); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ip": body.IP})
}

func (s *Server) handleClearBans(w http.ResponseWriter, r *http.Request) {
	if s.hooks.UnbanAll == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "clear bans unavailable"})
		return
	}
	n, err := s.hooks.UnbanAll(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cleared": n})
}

func (s *Server) handleTorrentStats(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	items, total, err := s.store.QueryTorrentStats(r.Context(), q.Get("q"), page, pageSize)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":    items,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	})
}

func (s *Server) handleIPRanks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	items, total, err := s.store.QueryIPRanks(r.Context(), q.Get("q"), page, pageSize)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":    items,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	})
}

func (s *Server) handleChartStats(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 {
		days = 7
	}
	stats, err := s.store.QueryChartStats(r.Context(), days, time.Now())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleIPHistory(w http.ResponseWriter, r *http.Request) {
	ip := strings.TrimSpace(r.URL.Query().Get("ip"))
	if ip == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ip is required"})
		return
	}
	detail, err := s.store.QueryIPDetail(r.Context(), ip, 50)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}


func (s *Server) handleGeoIP(w http.ResponseWriter, r *http.Request) {
	ip := strings.TrimSpace(r.URL.Query().Get("ip"))
	if ip == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ip is required"})
		return
	}
	writeJSON(w, http.StatusOK, s.geoip.Lookup(r.Context(), ip))
}

func (s *Server) handleGeoIPBatch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IPs []string `json:"ips"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	writeJSON(w, http.StatusOK, s.geoip.LookupBatch(r.Context(), body.IPs))
}

func (s *Server) handleBTNStatus(w http.ResponseWriter, r *http.Request) {
	c := s.hooks.GetBTNClient()
	if c == nil {
		writeJSON(w, http.StatusOK, btn.NetworkStatus{Enabled: false, ConfigResult: "BTN disabled"})
		return
	}
	writeJSON(w, http.StatusOK, c.Status())
}

func (s *Server) handleBTNReportStatus(w http.ResponseWriter, r *http.Request) {
	var c *btn.Client
	if s.hooks.GetBTNClient != nil {
		c = s.hooks.GetBTNClient()
	}
	filterType := strings.TrimSpace(r.URL.Query().Get("type"))
	switch filterType {
	case "", "submit_bans", "submit_swarm":
	default:
		filterType = ""
	}
	writeJSON(w, http.StatusOK, c.ReportStatus(r.Context(), filterType))
}

func (s *Server) handleBTNRules(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	var c *btn.Client
	if s.hooks.GetBTNClient != nil {
		c = s.hooks.GetBTNClient()
	}
	writeJSON(w, http.StatusOK, c.QueryCloudRules(q.Get("category"), q.Get("q"), page, pageSize))
}

func (s *Server) getIPQuery(w http.ResponseWriter) *btn.IPQueryClient {
	c := s.hooks.GetBTNClient()
	if c == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "BTN client not enabled"})
		return nil
	}
	iq := c.IPQuery()
	if iq == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "BTN ip_query ability not configured"})
		return nil
	}
	return iq
}

func (s *Server) handleBTNQueryIP(w http.ResponseWriter, r *http.Request) {
	iq := s.getIPQuery(w)
	if iq == nil {
		return
	}
	ip := strings.TrimSpace(r.URL.Query().Get("ip"))
	if ip == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ip is required"})
		return
	}
	raw, err := iq.QueryIP(r.Context(), ip)
	writeUpstream(w, raw, err)
}

func (s *Server) handleBTNLookup(w http.ResponseWriter, r *http.Request) {
	iq := s.getIPQuery(w)
	if iq == nil {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("query"))
	if q == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "query is required"})
		return
	}
	raw, err := iq.Lookup(r.Context(), q)
	writeUpstream(w, raw, err)
}

func (s *Server) handleBTNListComments(w http.ResponseWriter, r *http.Request) {
	iq := s.getIPQuery(w)
	if iq == nil {
		return
	}
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	if scope == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "scope is required"})
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	raw, err := iq.ListComments(r.Context(), scope, page, size)
	writeUpstream(w, raw, err)
}

func (s *Server) handleBTNCreateComment(w http.ResponseWriter, r *http.Request) {
	iq := s.getIPQuery(w)
	if iq == nil {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64*1024))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	raw, err := iq.CreateComment(r.Context(), body)
	writeUpstream(w, raw, err)
}

func (s *Server) handleBTNUpdateComment(w http.ResponseWriter, r *http.Request) {
	iq := s.getIPQuery(w)
	if iq == nil {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid comment id"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64*1024))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	raw, err := iq.UpdateComment(r.Context(), id, body)
	writeUpstream(w, raw, err)
}

func (s *Server) handleBTNDeleteComment(w http.ResponseWriter, r *http.Request) {
	iq := s.getIPQuery(w)
	if iq == nil {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid comment id"})
		return
	}
	if err := iq.DeleteComment(r.Context(), id); err != nil {
		writeUpstream(w, nil, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleBTNCommentCounts(w http.ResponseWriter, r *http.Request) {
	iq := s.getIPQuery(w)
	if iq == nil {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64*1024))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var ips []string
	if err := json.Unmarshal(body, &ips); err != nil {
		var wrapper struct {
			IPs []string `json:"ips"`
		}
		if err2 := json.Unmarshal(body, &wrapper); err2 != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "expected JSON array of IPs or {ips:[]}"})
			return
		}
		ips = wrapper.IPs
	}
	counts, err := iq.QueryCommentCounts(r.Context(), ips)
	if err != nil {
		writeUpstream(w, nil, err)
		return
	}
	writeJSON(w, http.StatusOK, counts)
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.hooks.GetConfig()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1024*1024))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.hooks.UpdateConfig(r.Context(), body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func writeUpstream(w http.ResponseWriter, raw json.RawMessage, err error) {
	if err != nil {
		var ue *btn.ErrUpstream
		if errors.As(err, &ue) {
			status := ue.Status
			if status < 400 || status >= 600 {
				status = http.StatusBadGateway
			}
			writeJSON(w, status, map[string]string{"error": ue.Error()})
			return
		}
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

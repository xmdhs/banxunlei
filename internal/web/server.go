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

//go:embed ui/*
var uiFS embed.FS

type OverviewData struct {
	ActiveIPs     int64             `json:"active_ips"`
	TotalBans     int64             `json:"total_bans"`
	TodayBans     int64             `json:"today_bans"`
	ExternalRules int64             `json:"external_rules"`
	LastScanAt    int64             `json:"last_scan_at"`
	LastScanError string            `json:"last_scan_error"`
	QBConnected   bool              `json:"qb_connected"`
	QBRoot        string            `json:"qb_root"`
	BTN           btn.NetworkStatus `json:"btn"`
}

type Hooks struct {
	GetOverview  func(ctx context.Context) (OverviewData, error)
	GetBTNClient func() *btn.Client
	UnbanIP      func(ctx context.Context, ip string) error
	GetConfig    func() (any, error)
	UpdateConfig func(ctx context.Context, raw json.RawMessage) error
}

type Server struct {
	store *store.Store
	hooks Hooks

	mu    sync.RWMutex
	token string
	srv   *http.Server
}

func NewServer(listen, token string, st *store.Store, hooks Hooks) *Server {
	s := &Server{
		store: st,
		hooks: hooks,
		token: token,
	}
	mux := http.NewServeMux()

	// Public health check
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// Authenticated API endpoints
	mux.Handle("GET /api/overview", s.auth(http.HandlerFunc(s.handleOverview)))
	mux.Handle("GET /api/bans", s.auth(http.HandlerFunc(s.handleListBans)))
	mux.Handle("POST /api/bans/unban", s.auth(http.HandlerFunc(s.handleUnban)))
	mux.Handle("GET /api/btn/status", s.auth(http.HandlerFunc(s.handleBTNStatus)))
	mux.Handle("GET /api/btn/ip", s.auth(http.HandlerFunc(s.handleBTNQueryIP)))
	mux.Handle("GET /api/btn/lookup", s.auth(http.HandlerFunc(s.handleBTNLookup)))
	mux.Handle("GET /api/btn/comments", s.auth(http.HandlerFunc(s.handleBTNListComments)))
	mux.Handle("POST /api/btn/comments", s.auth(http.HandlerFunc(s.handleBTNCreateComment)))
	mux.Handle("PUT /api/btn/comments/{id}", s.auth(http.HandlerFunc(s.handleBTNUpdateComment)))
	mux.Handle("DELETE /api/btn/comments/{id}", s.auth(http.HandlerFunc(s.handleBTNDeleteComment)))
	mux.Handle("POST /api/btn/comment-counts", s.auth(http.HandlerFunc(s.handleBTNCommentCounts)))
	mux.Handle("GET /api/config", s.auth(http.HandlerFunc(s.handleGetConfig)))
	mux.Handle("PUT /api/config", s.auth(http.HandlerFunc(s.handleUpdateConfig)))

	// Static embedded WebUI
	sub, _ := fs.Sub(uiFS, "ui")
	mux.Handle("/", http.FileServer(http.FS(sub)))

	s.srv = &http.Server{
		Addr:              listen,
		Handler:           mux,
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
	data, err := s.hooks.GetOverview(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handleListBans(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	activeOnly := q.Get("active") == "true" || q.Get("active") == "1"
	search := q.Get("q")
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	items, total, err := s.store.QueryBans(r.Context(), activeOnly, search, page, pageSize, time.Now().UnixMilli())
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

func (s *Server) handleBTNStatus(w http.ResponseWriter, r *http.Request) {
	c := s.hooks.GetBTNClient()
	if c == nil {
		writeJSON(w, http.StatusOK, btn.NetworkStatus{Enabled: false, ConfigResult: "BTN disabled"})
		return
	}
	writeJSON(w, http.StatusOK, c.Status())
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

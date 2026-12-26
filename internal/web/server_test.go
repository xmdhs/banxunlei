package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTokenRequiredAfterReload(t *testing.T) {
	s := NewServer("", "old", nil, Hooks{GetConfig: func() (any, error) { return struct{}{}, nil }})
	check := func(token string, expected int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/config", nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		s.srv.Handler.ServeHTTP(w, r)
		if w.Code != expected {
			t.Fatalf("期望 HTTP %d，实际为 %d", expected, w.Code)
		}
	}
	check("", 401)
	check("old", 200)
	s.SetToken("new")
	check("old", 401)
	check("new", 200)
	s.SetToken("")
	check("", 401)
	check("new", 401)
}

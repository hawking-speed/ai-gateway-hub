package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestVersionLagMinor(t *testing.T) {
	cases := []struct {
		cur, latest string
		want        int
	}{
		{"v8.1.17", "v8.1.17", 0},
		{"v8.1.17", "v8.4.0", 3},
		{"8.5.0", "8.2.0", 0},
		{"v1.9.0", "v2.0.0", 10},
		{"", "", 0},
	}
	for _, c := range cases {
		if got := versionLagMinor(c.cur, c.latest); got != c.want {
			t.Errorf("versionLagMinor(%q,%q)=%d want %d", c.cur, c.latest, got, c.want)
		}
	}
}

func TestCheckInternalToken(t *testing.T) {
	ps := &panelServer{cfg: config{InternalSecret: "s3cret-value"}}
	req := func(tok string) bool {
		r := httptest.NewRequest("GET", "/", nil)
		if tok != "" {
			r.Header.Set("X-Internal-Token", tok)
		}
		return ps.checkInternalToken(r)
	}
	if !req("s3cret-value") {
		t.Error("valid token rejected")
	}
	if req("wrong-value!!") || req("") || req("s3cret") {
		t.Error("invalid token accepted")
	}
	ps.cfg.InternalSecret = ""
	if req("") {
		t.Error("empty secret must never authenticate")
	}
}

func TestOpsCSRFOriginAndPostLogout(t *testing.T) {
	ps := &panelServer{
		cfg: config{
			RPOrigins: []string{"https://panel.example.com"},
		},
		sessions: map[string]time.Time{
			"sess1": time.Now().Add(time.Hour),
		},
	}

	checkOrigin := func(orig string) bool {
		r := httptest.NewRequest(http.MethodPost, "/api/ops/keys", nil)
		r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "sess1"})
		if orig != "" {
			r.Header.Set("Origin", orig)
		}
		return ps.isOpsAuthorized(r)
	}

	if !checkOrigin("https://panel.example.com") {
		t.Error("configured RPOrigin rejected")
	}
	if !checkOrigin("http://127.0.0.1:2080") || !checkOrigin("http://localhost:2080") {
		t.Error("loopback Origin rejected")
	}
	for _, evil := range []string{
		"http://localhost:80.evil.com",
		"http://127.0.0.1:80.evil.com",
		"https://localhost:2080",
		"https://evil.com",
	} {
		if checkOrigin(evil) {
			t.Errorf("evil Origin %q accepted", evil)
		}
	}

	recGet := httptest.NewRecorder()
	ps.handleLogout(recGet, httptest.NewRequest(http.MethodGet, "/auth/logout", nil))
	if recGet.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /auth/logout status = %d, want 405", recGet.Code)
	}
	recPost := httptest.NewRecorder()
	ps.handleLogout(recPost, httptest.NewRequest(http.MethodPost, "/auth/logout", nil))
	if recPost.Code != http.StatusOK {
		t.Errorf("POST /auth/logout status = %d, want 200", recPost.Code)
	}
}

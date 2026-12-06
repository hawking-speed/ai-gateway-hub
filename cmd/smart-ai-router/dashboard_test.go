package main

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"testing"
)

func TestIsLoopbackRemote(t *testing.T) {
	cases := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:54321", true},
		{"[::1]:54321", true},
		{"127.0.0.1", true},
		{"::1", true},
		{"192.168.1.50:12345", false},
		{"10.0.0.5:8080", false},
		{"invalid-addr", false},
	}
	for _, c := range cases {
		if got := isLoopbackRemote(c.addr); got != c.want {
			t.Errorf("isLoopbackRemote(%q) = %v, want %v", c.addr, got, c.want)
		}
	}
}

func TestDashboardProxyLoopbackAndMapping(t *testing.T) {
	var gotPath, gotToken, gotStatus string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotToken = r.Header.Get("X-Internal-Token")
		gotStatus = r.Header.Get("X-Local-Router-Status")
		w.WriteHeader(http.StatusOK)
	}))
	defer backend.Close()

	u, _ := url.Parse(backend.URL)
	sp := &smartProxy{lanProxy: httputil.NewSingleHostReverseProxy(u)}
	sp.lanHealthy.Store(true)
	dp := &dashboardProxy{
		internalSecret: "internal-test-secret",
		panelProxy:     sp,
	}

	// Non-loopback request to /_dashboard must be rejected with 403 and never reach backend
	reqRemote := httptest.NewRequest(http.MethodGet, "/_dashboard/api", nil)
	reqRemote.RemoteAddr = "192.168.1.50:4444"
	recRemote := httptest.NewRecorder()
	if handled := dp.handle(recRemote, reqRemote); !handled {
		t.Fatal("expected /_dashboard/api to be handled")
	}
	if recRemote.Code != http.StatusForbidden {
		t.Fatalf("non-loopback status = %d, want 403", recRemote.Code)
	}
	if gotPath != "" || gotToken != "" {
		t.Fatalf("non-loopback request reached backend: path=%q token=%q", gotPath, gotToken)
	}

	// Non-dashboard path should not be handled
	reqOther := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	reqOther.RemoteAddr = "127.0.0.1:4444"
	if dp.handle(httptest.NewRecorder(), reqOther) {
		t.Fatal("non-dashboard path should return false")
	}

	// Loopback requests map paths and inject X-Internal-Token
	mappings := []struct {
		in, want string
	}{
		{"/_dashboard", "/"},
		{"/_dashboard/", "/"},
		{"/_dashboard/api", "/api/dashboard"},
		{"/_dashboard/proxy/api/ops/keys", "/api/ops/keys"},
	}
	for _, m := range mappings {
		gotPath, gotToken, gotStatus = "", "", ""
		req := httptest.NewRequest(http.MethodGet, m.in, nil)
		req.RemoteAddr = "127.0.0.1:4444"
		rec := httptest.NewRecorder()
		if !dp.handle(rec, req) {
			t.Fatalf("expected %s to be handled", m.in)
		}
		if rec.Code != http.StatusOK || gotPath != m.want {
			t.Fatalf("%s -> status=%d path=%q, want 200 %q", m.in, rec.Code, gotPath, m.want)
		}
		if gotToken != "internal-test-secret" || gotStatus == "" {
			t.Fatalf("missing injected headers: token=%q status=%q", gotToken, gotStatus)
		}
	}
}

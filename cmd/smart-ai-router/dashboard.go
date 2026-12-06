package main

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
)

// dashboardProxy unifies local /_dashboard with phone ai-panel (single source of truth).
// It injects X-Internal-Token (so local loopback requires no extra login) and X-Local-Router-Status
// (so the UI renders live Mac/Windows LAN vs Cloudflare RTT pills).
type dashboardProxy struct {
	internalSecret string
	panelProxy     *smartProxy
	aiProxy        *smartProxy
	agyProxy       *smartProxy
	gptProxy       *smartProxy
}

func (dp *dashboardProxy) routerStatusHeader() string {
	modeOf := func(sp *smartProxy) (string, int64) {
		if sp == nil {
			return "cloudflare-tunnel", -1
		}
		if sp.lanHealthy.Load() {
			return "lan-direct", sp.lanRTTMs.Load()
		}
		return "cloudflare-tunnel", -1
	}
	aiM, aiR := modeOf(dp.aiProxy)
	agyM, agyR := modeOf(dp.agyProxy)
	gptM, gptR := modeOf(dp.gptProxy)
	raw, _ := json.Marshal(map[string]any{
		"aistudio_mode":    aiM,
		"aistudio_rtt_ms":  aiR,
		"antigravity_mode": agyM,
		"antigravity_rtt":  agyR,
		"gpt_mode":         gptM,
		"gpt_rtt":          gptR,
	})
	return string(raw)
}

func isLoopbackRemote(remoteAddr string) bool {
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	return ip != nil && ip.IsLoopback()
}

func (dp *dashboardProxy) handle(w http.ResponseWriter, r *http.Request) bool {
	if dp == nil || dp.panelProxy == nil {
		return false
	}
	p := r.URL.Path
	var targetPath string
	switch {
	case p == "/_dashboard" || p == "/_dashboard/":
		targetPath = "/"
	case p == "/_dashboard/api":
		targetPath = "/api/dashboard"
	case strings.HasPrefix(p, "/_dashboard/proxy/"):
		targetPath = strings.TrimPrefix(p, "/_dashboard/proxy")
	default:
		return false
	}

	if !isLoopbackRemote(r.RemoteAddr) {
		http.Error(w, "forbidden: dashboard proxy only accepts loopback requests", http.StatusForbidden)
		return true
	}

	req := r.Clone(r.Context())
	req.URL.Path = targetPath
	req.URL.RawPath = ""
	if dp.internalSecret != "" {
		req.Header.Set("X-Internal-Token", dp.internalSecret)
	} else {
		req.Header.Del("X-Internal-Token")
	}
	req.Header.Set("X-Local-Router-Status", dp.routerStatusHeader())
	dp.panelProxy.ServeHTTP(w, req)
	return true
}

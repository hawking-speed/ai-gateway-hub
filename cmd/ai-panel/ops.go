package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (ps *panelServer) isOpsAuthorized(r *http.Request) bool {
	if ps.checkInternalToken(r) {
		return true
	}
	if !ps.isAuthenticated(r) {
		return false
	}
	// CSRF Origin protection for cookie-authenticated mutating calls
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if orig := strings.TrimSpace(r.Header.Get("Origin")); orig != "" {
			allowed := false
			for _, o := range ps.cfg.RPOrigins {
				if strings.EqualFold(orig, o) {
					allowed = true
					break
				}
			}
			if !allowed {
				if u, err := url.Parse(orig); err == nil && u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost") {
					allowed = true
				}
			}
			if !allowed {
				return false
			}
		}
	}
	return true
}

func (ps *panelServer) proxyToPoolInternal(w http.ResponseWriter, r *http.Request, targetPath string) {
	if ps.cfg.PoolURL == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "pool_url not configured"})
		return
	}
	u := strings.TrimRight(ps.cfg.PoolURL, "/") + targetPath
	if r.URL.RawQuery != "" {
		u += "?" + r.URL.RawQuery
	}
	var body io.Reader
	if r.Body != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 256<<10))
		if len(raw) > 0 {
			body = bytes.NewReader(raw)
		}
	}
	req, err := http.NewRequest(r.Method, u, body)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	req.Header.Set("X-Internal-Token", ps.cfg.InternalSecret)
	if ct := r.Header.Get("Content-Type"); ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func (ps *panelServer) fetchPoolMetrics(from, to time.Time) map[string]any {
	if ps.cfg.PoolURL == "" {
		return nil
	}
	qs := url.Values{}
	qs.Set("from", from.UTC().Format(time.RFC3339))
	qs.Set("to", to.UTC().Format(time.RFC3339))
	req, err := http.NewRequest("GET", strings.TrimRight(ps.cfg.PoolURL, "/")+"/_internal/metrics?"+qs.Encode(), nil)
	if err != nil {
		return nil
	}
	req.Header.Set("X-Internal-Token", ps.cfg.InternalSecret)
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var out map[string]any
	if json.NewDecoder(resp.Body).Decode(&out) == nil {
		return out
	}
	return nil
}

func (ps *panelServer) handleOpsKeys(w http.ResponseWriter, r *http.Request) {
	if !ps.isOpsAuthorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	ps.proxyToPoolInternal(w, r, "/_internal/keys")
}

func (ps *panelServer) handleOpsFallbacks(w http.ResponseWriter, r *http.Request) {
	if !ps.isOpsAuthorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	ps.proxyToPoolInternal(w, r, "/_internal/fallbacks")
}

func (ps *panelServer) handleOpsLogs(w http.ResponseWriter, r *http.Request) {
	if !ps.isOpsAuthorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	ps.proxyToPoolInternal(w, r, "/_internal/logs")
}

func (ps *panelServer) handleOpsAIStudioToggle(w http.ResponseWriter, r *http.Request) {
	if !ps.isOpsAuthorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body); err != nil || body.ID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id is required"})
		return
	}
	c, err := ps.aiClient()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	action := "disable"
	if body.Enabled {
		action = "enable"
	}
	// AIStudio2API supports PATCH /api/accounts/{id} or POST /api/accounts/{id}/{enable|disable}
	payload, _ := json.Marshal(map[string]any{"enabled": body.Enabled})
	req, _ := http.NewRequest(http.MethodPatch, ps.cfg.AIStudioURL+"/api/accounts/"+url.PathEscape(body.ID), bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": body.ID, "enabled": body.Enabled})
		return
	}
	// Fallback endpoint format
	resp2, err2 := c.Post(ps.cfg.AIStudioURL+"/api/accounts/"+url.PathEscape(body.ID)+"/"+action, "application/json", bytes.NewReader([]byte("{}")))
	if err2 != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err2.Error()})
		return
	}
	raw2, _ := io.ReadAll(io.LimitReader(resp2.Body, 4096))
	resp2.Body.Close()
	if resp2.StatusCode >= 200 && resp2.StatusCode < 300 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": body.ID, "enabled": body.Enabled})
		return
	}
	writeJSON(w, resp2.StatusCode, map[string]string{"error": strings.TrimSpace(string(raw) + " " + string(raw2))})
}

func (ps *panelServer) handleOpsSettings(w http.ResponseWriter, r *http.Request) {
	if !ps.isOpsAuthorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ps.mu.RLock()
		st := ps.settings
		pkCount := len(ps.user.Passkeys)
		ps.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"passkey_only":  st.PasskeyOnly,
			"passkey_count": pkCount,
			"notify":        st.Notify,
		})
	case http.MethodPut, http.MethodPost:
		var in panelSettings
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		ps.mu.Lock()
		if in.PasskeyOnly && len(ps.user.Passkeys) == 0 {
			ps.mu.Unlock()
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先绑定至少 1 个 Passkey，才能开启 Passkey 独占模式"})
			return
		}
		if in.Notify.CooldownMinutes <= 0 {
			in.Notify.CooldownMinutes = 360
		}
		ps.settings = in
		ps.saveSettingsLocked()
		ps.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (ps *panelServer) handleOpsNotifyTest(w http.ResponseWriter, r *http.Request) {
	if !ps.isOpsAuthorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	st := ps.getSettings()
	res := ps.notifier.send(st.Notify, "", "🔔 AI 反代控制台测试通知", "如果你收到这条消息，说明主动告警推送已配置成功！", true)
	if len(res) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "尚未填写任何推送渠道（Bark / Telegram / 飞书 / 钉钉）"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": res})
}

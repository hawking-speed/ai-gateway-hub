package main

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

const (
	sessionCookieName = "ai_panel_session"
	sessionTTL        = 30 * 24 * time.Hour
	challengeTTL      = 5 * time.Minute
)

type storedPasskey struct {
	Label      string              `json:"label"`
	CreatedAt  time.Time           `json:"created_at"`
	Credential webauthn.Credential `json:"credential"`
}

type panelUser struct {
	ID          []byte          `json:"id"`
	Name        string          `json:"name"`
	DisplayName string          `json:"display_name"`
	Passkeys    []storedPasskey `json:"passkeys"`
}

func (u *panelUser) WebAuthnID() []byte          { return u.ID }
func (u *panelUser) WebAuthnName() string        { return u.Name }
func (u *panelUser) WebAuthnDisplayName() string { return u.DisplayName }
func (u *panelUser) WebAuthnCredentials() []webauthn.Credential {
	out := make([]webauthn.Credential, 0, len(u.Passkeys))
	for _, p := range u.Passkeys {
		out = append(out, p.Credential)
	}
	return out
}

type pendingChallenge struct {
	Data      *webauthn.SessionData
	ExpiresAt time.Time
}

type failTracker struct {
	Count   int
	ResetAt time.Time
}

type panelServer struct {
	cfg        config
	wa         *webauthn.WebAuthn
	mu         sync.RWMutex
	user       *panelUser
	sessions   map[string]time.Time
	challenges map[string]pendingChallenge
	fails      map[string]failTracker
	settings   panelSettings
	notifier   *alertNotifier
	warmup     warmupState
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newPanelServer(cfg config) *panelServer {
	if err := os.MkdirAll(cfg.DataDir, 0700); err != nil {
		log.Fatalf("mkdir data dir: %v", err)
	}

	wa, err := webauthn.New(&webauthn.Config{
		RPDisplayName: "AI 反代控制台",
		RPID:          cfg.RPID,
		RPOrigins:     cfg.RPOrigins,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementPreferred,
			UserVerification: protocol.VerificationRequired,
		},
	})
	if err != nil {
		log.Fatalf("init webauthn: %v", err)
	}

	ps := &panelServer{
		cfg:        cfg,
		wa:         wa,
		sessions:   make(map[string]time.Time),
		challenges: make(map[string]pendingChallenge),
		fails:      make(map[string]failTracker),
		notifier:   newAlertNotifier(),
	}
	ps.loadState()
	ps.loadSettings()
	return ps
}

func (ps *panelServer) passkeysPath() string { return filepath.Join(ps.cfg.DataDir, "passkeys.json") }
func (ps *panelServer) sessionsPath() string { return filepath.Join(ps.cfg.DataDir, "sessions.json") }

func (ps *panelServer) loadState() {
	if raw, err := os.ReadFile(ps.passkeysPath()); err == nil {
		var u panelUser
		if json.Unmarshal(raw, &u) == nil && len(u.ID) > 0 {
			ps.user = &u
		}
	}
	if ps.user == nil {
		uid := make([]byte, 32)
		_, _ = rand.Read(uid)
		ps.user = &panelUser{
			ID:          uid,
			Name:        ps.cfg.AdminUser,
			DisplayName: "AI 反代管理员",
			Passkeys:    []storedPasskey{},
		}
		ps.saveUserLocked()
	}

	if raw, err := os.ReadFile(ps.sessionsPath()); err == nil {
		var sm map[string]time.Time
		if json.Unmarshal(raw, &sm) == nil {
			now := time.Now()
			for k, exp := range sm {
				if exp.After(now) {
					ps.sessions[k] = exp
				}
			}
		}
	}
}

func (ps *panelServer) snapshotUserLocked() *panelUser {
	pks := make([]storedPasskey, len(ps.user.Passkeys))
	copy(pks, ps.user.Passkeys)
	return &panelUser{
		ID:          append([]byte(nil), ps.user.ID...),
		Name:        ps.user.Name,
		DisplayName: ps.user.DisplayName,
		Passkeys:    pks,
	}
}

func (ps *panelServer) saveUserLocked() {
	raw, _ := json.MarshalIndent(ps.user, "", "  ")
	_ = os.WriteFile(ps.passkeysPath(), raw, 0600)
}

func (ps *panelServer) saveSessionsLocked() {
	now := time.Now()
	clean := make(map[string]time.Time)
	for k, exp := range ps.sessions {
		if exp.After(now) {
			clean[k] = exp
		}
	}
	ps.sessions = clean
	raw, _ := json.MarshalIndent(clean, "", "  ")
	_ = os.WriteFile(ps.sessionsPath(), raw, 0600)
}

func (ps *panelServer) checkInternalToken(r *http.Request) bool {
	tok := strings.TrimSpace(r.Header.Get("X-Internal-Token"))
	sec := ps.cfg.InternalSecret
	return sec != "" && len(tok) == len(sec) && subtle.ConstantTimeCompare([]byte(tok), []byte(sec)) == 1
}

func (ps *panelServer) isAuthenticated(r *http.Request) bool {
	if ps.checkInternalToken(r) {
		return true
	}
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	ps.mu.RLock()
	exp, ok := ps.sessions[c.Value]
	ps.mu.RUnlock()
	return ok && exp.After(time.Now())
}

func (ps *panelServer) issueSession(w http.ResponseWriter, r *http.Request) {
	token := randHex(32)
	exp := time.Now().Add(sessionTTL)
	ps.mu.Lock()
	ps.sessions[token] = exp
	ps.saveSessionsLocked()
	ps.mu.Unlock()

	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  exp,
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (ps *panelServer) clientIP(r *http.Request) string {
	if cf := r.Header.Get("CF-Connecting-IP"); cf != "" {
		return cf
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	return r.RemoteAddr
}

func (ps *panelServer) checkRateLimit(ip string) bool {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ft, ok := ps.fails[ip]
	if ok && time.Now().Before(ft.ResetAt) && ft.Count >= 8 {
		return false
	}
	if ok && time.Now().After(ft.ResetAt) {
		delete(ps.fails, ip)
	}
	return true
}

func (ps *panelServer) recordFail(ip string) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ft := ps.fails[ip]
	if time.Now().After(ft.ResetAt) {
		ft = failTracker{Count: 0, ResetAt: time.Now().Add(5 * time.Minute)}
	}
	ft.Count++
	ps.fails[ip] = ft
}

func (ps *panelServer) clearFail(ip string) {
	ps.mu.Lock()
	delete(ps.fails, ip)
	ps.mu.Unlock()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (ps *panelServer) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !ps.isAuthenticated(r) {
		_, _ = w.Write([]byte(loginHTML))
		return
	}
	_, _ = w.Write([]byte(panelDashboardHTML))
}

func (ps *panelServer) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	ps.mu.RLock()
	pkCount := len(ps.user.Passkeys)
	pkOnly := ps.settings.PasskeyOnly && pkCount > 0
	ps.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": ps.isAuthenticated(r),
		"has_passkey":   pkCount > 0,
		"passkey_count": pkCount,
		"passkey_only":  pkOnly,
	})
}

func (ps *panelServer) handlePasswordLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	ps.mu.RLock()
	pkOnly := ps.settings.PasskeyOnly && len(ps.user.Passkeys) > 0
	ps.mu.RUnlock()
	if pkOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "已开启 Passkey 独占模式，请使用 Touch ID / Face ID / Windows Hello 登录"})
		return
	}
	ip := ps.clientIP(r)
	if !ps.checkRateLimit(ip) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "尝试次数过多，请 5 分钟后再试"})
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if subtle.ConstantTimeCompare([]byte(body.Password), []byte(ps.cfg.AdminPass)) != 1 {
		ps.recordFail(ip)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "密码错误"})
		return
	}
	ps.clearFail(ip)
	ps.issueSession(w, r)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (ps *panelServer) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		ps.mu.Lock()
		delete(ps.sessions, c.Value)
		ps.saveSessionsLocked()
		ps.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (ps *panelServer) handlePasskeyRegBegin(w http.ResponseWriter, r *http.Request) {
	if !ps.isAuthenticated(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先登录"})
		return
	}
	ps.mu.Lock()
	opts, session, err := ps.wa.BeginRegistration(ps.user)
	if err != nil {
		ps.mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	cid := randHex(16)
	ps.challenges[cid] = pendingChallenge{Data: session, ExpiresAt: time.Now().Add(challengeTTL)}
	ps.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"challenge_id": cid,
		"options":      opts,
	})
}

func (ps *panelServer) handlePasskeyRegFinish(w http.ResponseWriter, r *http.Request) {
	if !ps.isAuthenticated(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先登录"})
		return
	}
	cid := r.URL.Query().Get("challenge_id")
	label := strings.TrimSpace(r.URL.Query().Get("label"))
	if label == "" {
		label = "Apple Passkey"
	}

	ps.mu.Lock()
	pc, ok := ps.challenges[cid]
	delete(ps.challenges, cid)
	userSnap := ps.snapshotUserLocked()
	ps.mu.Unlock()
	if !ok || time.Now().After(pc.ExpiresAt) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "验证挑战已过期，请重试"})
		return
	}

	cred, err := ps.wa.FinishRegistration(userSnap, *pc.Data, r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Passkey 注册校验失败: " + err.Error()})
		return
	}

	ps.mu.Lock()
	ps.user.Passkeys = append(ps.user.Passkeys, storedPasskey{
		Label:      label,
		CreatedAt:  time.Now(),
		Credential: *cred,
	})
	ps.saveUserLocked()
	count := len(ps.user.Passkeys)
	ps.mu.Unlock()

	log.Printf("[passkey] 新增 Passkey 成功 (%s)，当前共 %d 个", label, count)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "passkey_count": count})
}

func (ps *panelServer) handlePasskeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	ps.mu.Lock()
	if len(ps.user.Passkeys) == 0 {
		ps.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "尚未绑定任何 Passkey，请先用密码登录后绑定"})
		return
	}
	opts, session, err := ps.wa.BeginLogin(ps.user)
	if err != nil {
		ps.mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	cid := randHex(16)
	ps.challenges[cid] = pendingChallenge{Data: session, ExpiresAt: time.Now().Add(challengeTTL)}
	ps.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"challenge_id": cid,
		"options":      opts,
	})
}

func (ps *panelServer) handlePasskeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	cid := r.URL.Query().Get("challenge_id")
	ps.mu.Lock()
	pc, ok := ps.challenges[cid]
	delete(ps.challenges, cid)
	userSnap := ps.snapshotUserLocked()
	ps.mu.Unlock()
	if !ok || time.Now().After(pc.ExpiresAt) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "登录挑战已过期，请重试"})
		return
	}

	cred, err := ps.wa.FinishLogin(userSnap, *pc.Data, r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Passkey 验证失败: " + err.Error()})
		return
	}

	// Update sign count
	ps.mu.Lock()
	for i := range ps.user.Passkeys {
		if bytes.Equal(ps.user.Passkeys[i].Credential.ID, cred.ID) {
			ps.user.Passkeys[i].Credential = *cred
			break
		}
	}
	ps.saveUserLocked()
	ps.mu.Unlock()

	ps.issueSession(w, r)
	log.Printf("[passkey] Passkey 指纹登录成功 (IP=%s)", ps.clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (ps *panelServer) handlePasskeyList(w http.ResponseWriter, r *http.Request) {
	if !ps.isAuthenticated(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	type item struct {
		ID        string    `json:"id"`
		Label     string    `json:"label"`
		CreatedAt time.Time `json:"created_at"`
	}
	list := make([]item, 0, len(ps.user.Passkeys))
	for _, p := range ps.user.Passkeys {
		list = append(list, item{
			ID:        base64.RawURLEncoding.EncodeToString(p.Credential.ID),
			Label:     p.Label,
			CreatedAt: p.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"passkeys": list})
}

// Local upstream clients (talking directly to phone 127.0.0.1:2048 & 127.0.0.1:8017)
func (ps *panelServer) agyClient() (*http.Client, error) {
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Timeout: 12 * time.Second, Jar: jar}
	body, _ := json.Marshal(map[string]string{"username": ps.cfg.AdminUser, "password": ps.cfg.AdminPass})
	resp, err := client.Post(ps.cfg.AGYURL+"/api/session", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return client, nil
}

func (ps *panelServer) aiClient() (*http.Client, error) {
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Timeout: 12 * time.Second, Jar: jar}
	body, _ := json.Marshal(map[string]string{"username": ps.cfg.AdminUser, "password": ps.cfg.AdminPass})
	resp, err := client.Post(ps.cfg.AIStudioURL+"/api/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return client, nil
}

func parseSignalFloat(signals map[string]any, key string) (float64, bool) {
	v, ok := signals[key]
	if !ok || v == nil {
		return 0, false
	}
	switch t := v.(type) {
	case float64:
		return t, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func parseSignalUnixISO(signals map[string]any, key string) string {
	f, ok := parseSignalFloat(signals, key)
	if !ok || f <= 0 {
		return ""
	}
	return time.Unix(int64(f), 0).UTC().Format(time.RFC3339)
}

func (ps *panelServer) fetchGPTSummary() map[string]any {
	out := map[string]any{
		"accounts":        []map[string]any{},
		"model_count":     0,
		"in_flight":       0,
		"requests":        0,
		"succeeded":       0,
		"failed":          0,
		"current_version": ps.cfg.GPTVersion,
	}
	if ps.cfg.GPTURL == "" {
		return out
	}
	c := &http.Client{Timeout: 8 * time.Second}

	// 1. Auth files + Codex real-time 5h / weekly quota signals
	if req, err := http.NewRequest("GET", ps.cfg.GPTURL+"/v0/management/auth-files", nil); err == nil {
		req.Header.Set("Authorization", "Bearer "+ps.cfg.GPTMgmtSecret)
		if resp, err := c.Do(req); err == nil {
			var payload struct {
				Files []map[string]any `json:"files"`
			}
			if resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&payload) == nil {
				accts := make([]map[string]any, 0, len(payload.Files))
				totalSucc, totalFail := 0, 0
				for _, f := range payload.Files {
					email, _ := f["email"].(string)
					if email == "" {
						email, _ = f["account"].(string)
					}
					plan := ""
					subUntil := ""
					if idt, ok := f["id_token"].(map[string]any); ok {
						plan, _ = idt["plan_type"].(string)
						subUntil, _ = idt["chatgpt_subscription_active_until"].(string)
					}
					succ := 0
					if v, ok := f["success"].(float64); ok {
						succ = int(v)
					}
					fail := 0
					if v, ok := f["failed"].(float64); ok {
						fail = int(v)
					}
					totalSucc += succ
					totalFail += fail

					var signals map[string]any
					observedAt := ""
					if q, ok := f["quota"].(map[string]any); ok {
						if s, ok := q["signals"].(map[string]any); ok {
							signals = s
						}
						observedAt, _ = q["observed_at"].(string)
					}
					var p5Rem, wkRem any
					p5Reset := ""
					wkReset := ""
					credits := ""
					if signals != nil {
						if used, ok := parseSignalFloat(signals, "X-Codex-Primary-Used-Percent"); ok {
							rem := 1.0 - used/100.0
							if rem < 0 {
								rem = 0
							}
							p5Rem = rem
						}
						p5Reset = parseSignalUnixISO(signals, "X-Codex-Primary-Reset-At")
						if used, ok := parseSignalFloat(signals, "X-Codex-Secondary-Used-Percent"); ok {
							rem := 1.0 - used/100.0
							if rem < 0 {
								rem = 0
							}
							wkRem = rem
						}
						wkReset = parseSignalUnixISO(signals, "X-Codex-Secondary-Reset-At")
						if cr, ok := signals["X-Codex-Credits-Balance"].(string); ok {
							credits = cr
						}
						if plan == "" {
							plan, _ = signals["X-Codex-Plan-Type"].(string)
						}
					}
					cooldownCount := 0
					if cds, ok := f["cooldowns"].([]any); ok {
						cooldownCount = len(cds)
					}
					accts = append(accts, map[string]any{
						"id":                 f["id"],
						"email":              email,
						"provider":           f["provider"],
						"plan":               plan,
						"subscription_until": subUntil,
						"status":             f["status"],
						"status_message":     f["status_message"],
						"disabled":           f["disabled"],
						"unavailable":        f["unavailable"],
						"cooldown_count":     cooldownCount,
						"success":            succ,
						"failed":             fail,
						"recent_requests":    f["recent_requests"],
						"primary_remaining":  p5Rem,
						"primary_reset_at":   p5Reset,
						"weekly_remaining":   wkRem,
						"weekly_reset_at":    wkReset,
						"credits_balance":    credits,
						"observed_at":        observedAt,
					})
				}
				out["accounts"] = accts
				out["requests"] = totalSucc + totalFail
				out["succeeded"] = totalSucc
				out["failed"] = totalFail
			}
			resp.Body.Close()
		}
	}

	// 2. Models count
	if req, err := http.NewRequest("GET", ps.cfg.GPTURL+"/v1/models", nil); err == nil {
		req.Header.Set("Authorization", "Bearer "+ps.cfg.ProxyAPIKey)
		if resp, err := c.Do(req); err == nil {
			var d map[string]any
			if json.NewDecoder(resp.Body).Decode(&d) == nil {
				if arr, ok := d["data"].([]any); ok {
					out["model_count"] = len(arr)
				}
			}
			resp.Body.Close()
		}
	}

	// 3. In-flight requests
	if req, err := http.NewRequest("GET", ps.cfg.GPTURL+"/v8/management/observability/requests/in-flight", nil); err == nil {
		req.Header.Set("Authorization", "Bearer "+ps.cfg.GPTMgmtSecret)
		if resp, err := c.Do(req); err == nil {
			var d struct {
				InFlight int `json:"in_flight"`
			}
			if resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&d) == nil {
				out["in_flight"] = d.InFlight
			}
			resp.Body.Close()
		}
	}

	_, _, gptUpd := ps.warmup.getUpdates()
	if gptUpd != nil {
		out["latest_version"] = gptUpd.Latest
		out["update_available"] = gptUpd.Available
	}
	return out
}

func (ps *panelServer) handleGPTSummaryAPI(w http.ResponseWriter, r *http.Request) {
	// Strictly require Passkey session OR dedicated X-Internal-Token (NEVER accept client proxy API keys)
	if !ps.isAuthenticated(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	writeJSON(w, http.StatusOK, ps.fetchGPTSummary())
}

func (ps *panelServer) handleDashboardAPI(w http.ResponseWriter, r *http.Request) {
	if !ps.isAuthenticated(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	forceRefresh := r.URL.Query().Get("refresh") == "1"
	rangeKey := r.URL.Query().Get("range")
	if rangeKey == "" {
		rangeKey = "24h"
	}

	now := time.Now()
	toTime := now
	var fromTime time.Time

	parseTimeParam := func(raw string) (time.Time, bool) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return time.Time{}, false
		}
		if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			return t, true
		}
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			return t, true
		}
		return time.Time{}, false
	}

	switch rangeKey {
	case "today":
		if t, ok := parseTimeParam(r.URL.Query().Get("from")); ok {
			fromTime = t
		} else {
			fromTime = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		}
	case "3d":
		fromTime = now.Add(-3 * 24 * time.Hour)
	case "7d":
		fromTime = now.Add(-7 * 24 * time.Hour)
	case "30d":
		fromTime = now.Add(-30 * 24 * time.Hour)
	case "custom":
		f, okF := parseTimeParam(r.URL.Query().Get("from"))
		t, okT := parseTimeParam(r.URL.Query().Get("to"))
		if !okT {
			t = now
		}
		if okF && t.After(f) {
			fromTime = f
			toTime = t
		} else {
			rangeKey = "24h"
			fromTime = now.Add(-24 * time.Hour)
		}
	default:
		rangeKey = "24h"
		fromTime = now.Add(-24 * time.Hour)
	}

	qs := url.Values{}
	qs.Set("from", fromTime.UTC().Format(time.RFC3339))
	qs.Set("to", toTime.UTC().Format(time.RFC3339))
	usageQuery := qs.Encode()

	ps.mu.RLock()
	pkCount := len(ps.user.Passkeys)
	pkOnly := ps.settings.PasskeyOnly && pkCount > 0
	notifyOn := ps.settings.Notify.Enabled
	ps.mu.RUnlock()

	result := map[string]any{
		"timestamp":      now.Format("2006-01-02 15:04:05"),
		"range":          rangeKey,
		"from":           fromTime.UTC().Format(time.RFC3339),
		"to":             toTime.UTC().Format(time.RFC3339),
		"passkey_count":  pkCount,
		"passkey_only":   pkOnly,
		"notify_enabled": notifyOn,
		"api_key":        ps.cfg.ProxyAPIKey,
		"public_urls":    ps.cfg.PublicURLs,
		"local_proxy":    ps.checkInternalToken(r),
	}
	if routerRaw := strings.TrimSpace(r.Header.Get("X-Local-Router-Status")); routerRaw != "" {
		var rm map[string]any
		if json.Unmarshal([]byte(routerRaw), &rm) == nil {
			result["router"] = rm
		}
	}

	var agyModelsRaw []any
	var agyStatusMap map[string]any
	var agyAcctsTyped []agyAccountItem
	if client, err := ps.agyClient(); err == nil {
		if forceRefresh {
			if rr, err := client.Post(ps.cfg.AGYURL+"/api/accounts/refresh", "application/json", bytes.NewReader([]byte("{}"))); err == nil {
				io.Copy(io.Discard, rr.Body)
				rr.Body.Close()
			}
			go ps.refreshUpdates()
		}
		if resp, err := client.Get(ps.cfg.AGYURL + "/api/status"); err == nil {
			var d map[string]any
			if json.NewDecoder(resp.Body).Decode(&d) == nil {
				agyStatusMap = d
				result["agy_status"] = d
			}
			resp.Body.Close()
		}
		if resp, err := client.Get(ps.cfg.AGYURL + "/api/accounts"); err == nil {
			var raw bytes.Buffer
			_, _ = io.Copy(&raw, resp.Body)
			resp.Body.Close()
			var d map[string]any
			if json.Unmarshal(raw.Bytes(), &d) == nil {
				result["agy_accounts"] = d["accounts"]
			}
			var typed struct {
				Accounts []agyAccountItem `json:"accounts"`
			}
			if json.Unmarshal(raw.Bytes(), &typed) == nil && len(typed.Accounts) > 0 {
				agyAcctsTyped = typed.Accounts
				ps.warmup.observeAccounts(typed.Accounts)
			}
		}
		if resp, err := client.Get(ps.cfg.AGYURL + "/api/models"); err == nil {
			var d map[string]any
			if json.NewDecoder(resp.Body).Decode(&d) == nil {
				if arr, ok := d["models"].([]any); ok {
					agyModelsRaw = arr
					result["agy_model_count"] = len(arr)
				}
			}
			resp.Body.Close()
		}
		if resp, err := client.Get(ps.cfg.AGYURL + "/api/usage?" + usageQuery); err == nil {
			var d map[string]any
			if json.NewDecoder(resp.Body).Decode(&d) == nil {
				result["agy_usage"] = d
			}
			resp.Body.Close()
		}
	}

	if client, err := ps.aiClient(); err == nil {
		if resp, err := client.Get(ps.cfg.AIStudioURL + "/api/status"); err == nil {
			var d map[string]any
			if json.NewDecoder(resp.Body).Decode(&d) == nil {
				result["aistudio_status"] = d
			}
			resp.Body.Close()
		}
		if resp, err := client.Get(ps.cfg.AIStudioURL + "/api/accounts"); err == nil {
			var d map[string]any
			if json.NewDecoder(resp.Body).Decode(&d) == nil {
				result["aistudio_accounts"] = d["accounts"]
			}
			resp.Body.Close()
		}
		if resp, err := client.Get(ps.cfg.AIStudioURL + "/api/usage?" + usageQuery); err == nil {
			var d map[string]any
			if json.NewDecoder(resp.Body).Decode(&d) == nil {
				result["aistudio_usage"] = d
			}
			resp.Body.Close()
		}
	}

	mClient := &http.Client{Timeout: 8 * time.Second}
	req, _ := http.NewRequest("GET", ps.cfg.AIStudioURL+"/v1/models", nil)
	req.Header.Set("Authorization", "Bearer "+ps.cfg.ProxyAPIKey)
	if resp, err := mClient.Do(req); err == nil {
		var d map[string]any
		if json.NewDecoder(resp.Body).Decode(&d) == nil {
			if arr, ok := d["data"].([]any); ok {
				result["aistudio_model_count"] = len(arr)
			}
		}
		resp.Body.Close()
	}

	gptSummary := ps.fetchGPTSummary()
	gptAccts, _ := gptSummary["accounts"].([]map[string]any)
	result["gpt_accounts"] = gptAccts
	result["gpt_model_count"] = gptSummary["model_count"]
	result["gpt_status"] = map[string]any{
		"in_flight":        gptSummary["in_flight"],
		"requests":         gptSummary["requests"],
		"succeeded":        gptSummary["succeeded"],
		"failed":           gptSummary["failed"],
		"current_version":  gptSummary["current_version"],
		"latest_version":   gptSummary["latest_version"],
		"update_available": gptSummary["update_available"],
	}

	if r.URL.Query().Get("ping") == "1" {
		pingResults := map[string]any{}
		pClient := &http.Client{Timeout: 25 * time.Second}

		t0 := time.Now()
		pReq, _ := http.NewRequest("POST", ps.cfg.AIStudioURL+"/v1/chat/completions", bytes.NewReader([]byte(`{"model":"gemini-3.5-flash-lite(none)","messages":[{"role":"user","content":"Reply OK"}],"temperature":0}`)))
		pReq.Header.Set("Authorization", "Bearer "+ps.cfg.ProxyAPIKey)
		pReq.Header.Set("Content-Type", "application/json")
		if resp, err := pClient.Do(pReq); err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			pingResults["aistudio"] = map[string]any{"status": resp.StatusCode, "ms": time.Since(t0).Milliseconds()}
		} else {
			pingResults["aistudio"] = map[string]any{"error": err.Error()}
		}

		t1 := time.Now()
		aReq, _ := http.NewRequest("POST", ps.cfg.AGYURL+"/v1/chat/completions", bytes.NewReader([]byte(`{"model":"gemini-3.5-flash-lite","messages":[{"role":"user","content":"Reply OK"}],"temperature":0}`)))
		aReq.Header.Set("Authorization", "Bearer "+ps.cfg.ProxyAPIKey)
		aReq.Header.Set("Content-Type", "application/json")
		if resp, err := pClient.Do(aReq); err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			pingResults["antigravity"] = map[string]any{"status": resp.StatusCode, "ms": time.Since(t1).Milliseconds()}
		} else {
			pingResults["antigravity"] = map[string]any{"error": err.Error()}
		}

		if ps.cfg.GPTURL != "" {
			t2 := time.Now()
			gReq, _ := http.NewRequest("POST", ps.cfg.GPTURL+"/v1/chat/completions", bytes.NewReader([]byte(`{"model":"gpt-6.2-sol","messages":[{"role":"user","content":"Reply OK"}],"max_tokens":8}`)))
			gReq.Header.Set("Authorization", "Bearer "+ps.cfg.ProxyAPIKey)
			gReq.Header.Set("Content-Type", "application/json")
			if resp, err := pClient.Do(gReq); err == nil {
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				pingResults["gpt"] = map[string]any{"status": resp.StatusCode, "ms": time.Since(t2).Milliseconds()}
			} else {
				pingResults["gpt"] = map[string]any{"error": err.Error()}
			}
		}
		result["ping"] = pingResults
	}

	if pm := ps.fetchPoolMetrics(fromTime, toTime); pm != nil {
		result["pool_metrics"] = pm
	}

	agyUpd, aiUpd, gptUpd := ps.warmup.getUpdates()
	result["notices"] = extractSecurityAndNotices(agyModelsRaw, agyStatusMap, agyUpd, aiUpd, gptUpd, agyAcctsTyped, result["aistudio_accounts"], gptAccts)
	result["warmup"] = ps.warmup.snapshot()
	writeJSON(w, http.StatusOK, result)
}

func main() {
	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("[ai-panel] config error: %v", err)
	}
	if cfg.TZ != "" {
		if loc, err := time.LoadLocation(cfg.TZ); err == nil {
			time.Local = loc
		}
	}

	ps := newPanelServer(cfg)
	go ps.startPassiveMonitor()

	mux := http.NewServeMux()
	mux.HandleFunc("/", ps.handleIndex)
	mux.HandleFunc("/auth/status", ps.handleAuthStatus)
	mux.HandleFunc("/auth/password", ps.handlePasswordLogin)
	mux.HandleFunc("/auth/logout", ps.handleLogout)
	mux.HandleFunc("/auth/passkey/register/begin", ps.handlePasskeyRegBegin)
	mux.HandleFunc("/auth/passkey/register/finish", ps.handlePasskeyRegFinish)
	mux.HandleFunc("/auth/passkey/login/begin", ps.handlePasskeyLoginBegin)
	mux.HandleFunc("/auth/passkey/login/finish", ps.handlePasskeyLoginFinish)
	mux.HandleFunc("/auth/passkey/list", ps.handlePasskeyList)
	mux.HandleFunc("/api/dashboard", ps.handleDashboardAPI)
	mux.HandleFunc("/api/gpt-summary", ps.handleGPTSummaryAPI)
	mux.HandleFunc("/api/ops/keys", ps.handleOpsKeys)
	mux.HandleFunc("/api/ops/fallbacks", ps.handleOpsFallbacks)
	mux.HandleFunc("/api/ops/logs", ps.handleOpsLogs)
	mux.HandleFunc("/api/ops/aistudio/toggle", ps.handleOpsAIStudioToggle)
	mux.HandleFunc("/api/ops/settings", ps.handleOpsSettings)
	mux.HandleFunc("/api/ops/notify/test", ps.handleOpsNotifyTest)

	log.Printf("[ai-panel] listening on %s (RPID=%s, Origins=%v, Pool=%s)", cfg.ListenAddr, cfg.RPID, cfg.RPOrigins, cfg.PoolURL)
	if err := http.ListenAndServe(cfg.ListenAddr, mux); err != nil {
		log.Fatal(err)
	}
}

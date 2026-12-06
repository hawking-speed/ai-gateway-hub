package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	modelRefreshInterval    = 5 * time.Minute
	capacityRefreshInterval = 2 * time.Minute
	default429Cooldown      = 120 * time.Second
	min429Cooldown          = 45 * time.Second
	max429Cooldown          = 180 * time.Second
	defaultErrorCooldown    = 20 * time.Second
	maxRetryBodySize        = 32 << 20 // 32 MiB
	maxFailoverErrorSample  = 16 << 10
	headerTimeout           = 30 * time.Minute
)

var earliestAvailableRe = regexp.MustCompile(`earliest available at ([0-9T:\-]+Z)`)

type backend struct {
	name          string
	targetURL     *url.URL
	transport     *http.Transport
	inflight      atomic.Int64
	totalReqs     atomic.Int64
	total429      atomic.Int64
	totalErrors   atomic.Int64
	totalFailover atomic.Int64
	dynReady      atomic.Int64 // live ready account count discovered from admin API

	mu        sync.RWMutex
	models    map[string]bool
	rawModels []json.RawMessage
	cooldowns map[string]time.Time
}

func newBackend(name, rawURL string) *backend {
	u, err := url.Parse(rawURL)
	if err != nil {
		log.Fatalf("[%s] invalid target URL %q: %v", name, rawURL, err)
	}
	tr := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   3 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          128,
		MaxIdleConnsPerHost:   128,
		IdleConnTimeout:       120 * time.Second,
		ResponseHeaderTimeout: headerTimeout,
	}
	return &backend{
		name:      name,
		targetURL: u,
		transport: tr,
		models:    make(map[string]bool),
		cooldowns: make(map[string]time.Time),
	}
}

func isFastTranslateModel(model string) bool {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "gemini-3.6-flash", "gemini-3.6-flash(none)",
		"gemini-3.8-flash(none)", "gemini-3.8-flash(minimal)",
		"gemini-3.5-flash-lite", "gemini-3.5-flash-lite(none)",
		"gemini-3.1-flash-lite", "gemini-3.1-flash-lite(none)",
		"translate-fast":
		return true
	}
	return false
}

func isHydrogenModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return m == "gemini-4-hydrogen" || strings.HasPrefix(m, "gemini-4-hydrogen(")
}

func isStudentProFirstModel(model string) bool {
	return isFastTranslateModel(model) || isHydrogenModel(model)
}

func isGPTFallbackModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if strings.HasPrefix(m, "gpt-oss") {
		return false
	}
	return strings.HasPrefix(m, "gpt-") || strings.HasPrefix(m, "codex") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4")
}

func (p *poolServer) rewriteBodyForBackend(backendName, origModel string, body []byte) []byte {
	if len(body) == 0 || origModel == "" {
		return body
	}
	m := strings.ToLower(strings.TrimSpace(origModel))
	var targetModel, forceEffort string

	if backendName == "antigravity" && strings.HasPrefix(m, "gemini-4-hydrogen(") && strings.HasSuffix(m, ")") {
		targetModel = "gemini-4-hydrogen"
		forceEffort = strings.TrimSuffix(strings.TrimPrefix(m, "gemini-4-hydrogen("), ")")
	} else if rules, ok := p.cfg.ModelRewrites[backendName]; ok {
		if r, ok := rules[m]; ok {
			targetModel = r.TargetModel
			forceEffort = r.ForceEffort
		}
	}
	if targetModel == "" && forceEffort == "" {
		return body
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return body
	}
	if targetModel != "" {
		obj["model"] = targetModel
	}
	if forceEffort != "" {
		if _, exists := obj["reasoning_effort"]; !exists {
			obj["reasoning_effort"] = forceEffort
		}
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return body
	}
	return out
}

func (b *backend) supportsModel(model string) bool {
	if model == "" {
		return b.name != "gpt"
	}
	if isStudentProFirstModel(model) {
		return b.name != "gpt"
	}
	b.mu.RLock()
	hasCatalog := len(b.models) > 0
	ok := b.models[model]
	b.mu.RUnlock()
	if hasCatalog {
		if ok {
			return true
		}
		if b.name == "aistudio" {
			if idx := strings.IndexByte(model, '('); idx > 0 {
				base := model[:idx]
				b.mu.RLock()
				baseOK := b.models[base]
				b.mu.RUnlock()
				if baseOK {
					return true
				}
			}
		}
		return false
	}
	m := strings.ToLower(model)
	if isGPTFallbackModel(m) {
		return b.name == "gpt"
	}
	if strings.HasPrefix(m, "claude-") || strings.HasPrefix(m, "gpt-oss") {
		return b.name == "antigravity"
	}
	return b.name != "gpt"
}

func (b *backend) isCooling(model string, now time.Time) (bool, time.Time) {
	if model == "" {
		return false, time.Time{}
	}
	b.mu.RLock()
	until, ok := b.cooldowns[model]
	b.mu.RUnlock()
	if ok && now.Before(until) {
		return true, until
	}
	return false, time.Time{}
}

func (b *backend) setCooldown(model string, d time.Duration) {
	if model == "" {
		model = "*"
	}
	until := time.Now().Add(d)
	b.mu.Lock()
	if prev, ok := b.cooldowns[model]; !ok || until.After(prev) {
		b.cooldowns[model] = until
	}
	b.mu.Unlock()
}

func (b *backend) clearCooldown(model string) {
	if model == "" {
		return
	}
	b.mu.Lock()
	delete(b.cooldowns, model)
	b.mu.Unlock()
}

func (b *backend) capacitiesForModel(model string) (base float64, maxCap float64) {
	ready := b.dynReady.Load()
	if b.name == "aistudio" {
		if ready > 0 {
			return float64(ready), float64(ready)
		}
		return 5.0, 5.0
	}
	if ready > 0 {
		// Conservative AGY concurrency: 2x ready accounts
		c := float64(ready * 2)
		return c, c * 1.5
	}
	return 2.0, 4.0
}

func (b *backend) snapshot(now time.Time) map[string]any {
	b.mu.RLock()
	modelCount := len(b.models)
	cooled := make(map[string]int)
	for m, until := range b.cooldowns {
		if now.Before(until) {
			cooled[m] = int(until.Sub(now).Seconds())
		}
	}
	b.mu.RUnlock()
	baseCap, maxCap := b.capacitiesForModel("")
	return map[string]any{
		"inflight":       b.inflight.Load(),
		"model_count":    modelCount,
		"ready_accounts": b.dynReady.Load(),
		"base_cap":       baseCap,
		"max_cap":        maxCap,
		"cooled_models":  cooled,
		"total_requests": b.totalReqs.Load(),
		"total_429":      b.total429.Load(),
		"total_errors":   b.totalErrors.Load(),
		"total_failover": b.totalFailover.Load(),
	}
}

type poolServer struct {
	cfg      *poolConfig
	store    *poolStore
	ai       *backend
	agy      *backend
	gpt      *backend
	fbClient *http.Client
	pickMu   sync.Mutex
}

func newPoolServer(cfg *poolConfig, store *poolStore) *poolServer {
	p := &poolServer{
		cfg:   cfg,
		store: store,
		ai:    newBackend("aistudio", cfg.AIStudioURL),
		agy:   newBackend("antigravity", cfg.AGYURL),
		gpt:   newBackend("gpt", cfg.GPTURL),
		fbClient: &http.Client{
			Transport: &http.Transport{
				DialContext: (&net.Dialer{
					Timeout:   10 * time.Second,
					KeepAlive: 30 * time.Second,
				}).DialContext,
				MaxIdleConns:          64,
				IdleConnTimeout:       90 * time.Second,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: headerTimeout,
				ForceAttemptHTTP2:     true,
			},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	go p.refreshModelsLoop()
	if cfg.AdminUser != "" && cfg.AdminPass != "" {
		go p.refreshCapacityLoop()
	}
	return p
}

func (p *poolServer) refreshModelsLoop() {
	p.refreshBackendModels(p.ai)
	p.refreshBackendModels(p.agy)
	p.refreshBackendModels(p.gpt)
	ticker := time.NewTicker(modelRefreshInterval)
	defer ticker.Stop()
	for range ticker.C {
		p.refreshBackendModels(p.ai)
		p.refreshBackendModels(p.agy)
		p.refreshBackendModels(p.gpt)
	}
}

func (p *poolServer) refreshCapacityLoop() {
	p.refreshReadyCounts()
	ticker := time.NewTicker(capacityRefreshInterval)
	defer ticker.Stop()
	for range ticker.C {
		p.refreshReadyCounts()
	}
}

func (p *poolServer) refreshReadyCounts() {
	loginBody, _ := json.Marshal(map[string]string{"username": p.cfg.AdminUser, "password": p.cfg.AdminPass})
	// AI Studio ready accounts
	if jar, err := cookiejar.New(nil); err == nil {
		c := &http.Client{Timeout: 8 * time.Second, Jar: jar}
		if r, err := c.Post(p.cfg.AIStudioURL+"/api/auth/login", "application/json", bytes.NewReader(loginBody)); err == nil {
			io.Copy(io.Discard, r.Body)
			r.Body.Close()
			if resp, err := c.Get(p.cfg.AIStudioURL + "/api/accounts"); err == nil {
				var d struct {
					Accounts []struct {
						Enabled bool   `json:"enabled"`
						State   string `json:"state"`
					} `json:"accounts"`
				}
				if json.NewDecoder(resp.Body).Decode(&d) == nil {
					var n int64
					for _, a := range d.Accounts {
						if a.Enabled && (a.State == "ready" || a.State == "busy") {
							n++
						}
					}
					if n > 0 {
						p.ai.dynReady.Store(n)
					}
				}
				resp.Body.Close()
			}
		}
	}
	// AGY ready accounts
	if jar, err := cookiejar.New(nil); err == nil {
		c := &http.Client{Timeout: 8 * time.Second, Jar: jar}
		if r, err := c.Post(p.cfg.AGYURL+"/api/session", "application/json", bytes.NewReader(loginBody)); err == nil {
			io.Copy(io.Discard, r.Body)
			r.Body.Close()
			if resp, err := c.Get(p.cfg.AGYURL + "/api/accounts"); err == nil {
				var d struct {
					Accounts []struct {
						State string `json:"state"`
					} `json:"accounts"`
				}
				if json.NewDecoder(resp.Body).Decode(&d) == nil {
					var n int64
					for _, a := range d.Accounts {
						if a.State == "ready" {
							n++
						}
					}
					if n > 0 {
						p.agy.dynReady.Store(n)
					}
				}
				resp.Body.Close()
			}
		}
	}
}

func (p *poolServer) refreshBackendModels(b *backend) {
	u := *b.targetURL
	u.Path = "/v1/models"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+p.cfg.UpstreamAPIKey)
	client := &http.Client{Transport: b.transport, Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var payload struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return
	}
	models := make(map[string]bool, len(payload.Data))
	for _, raw := range payload.Data {
		var item struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &item) == nil && item.ID != "" {
			models[item.ID] = true
		}
	}
	if len(models) > 0 {
		b.mu.Lock()
		b.models = models
		b.rawModels = payload.Data
		b.mu.Unlock()
	}
}

func (p *poolServer) checkInternalAuth(r *http.Request) bool {
	tok := strings.TrimSpace(r.Header.Get("X-Internal-Token"))
	if tok == "" {
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			tok = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		}
	}
	sec := p.cfg.InternalSecret
	return sec != "" && len(tok) == len(sec) && subtle.ConstantTimeCompare([]byte(tok), []byte(sec)) == 1
}

func extractClientAPIKey(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	if k := r.Header.Get("x-api-key"); k != "" {
		return strings.TrimSpace(k)
	}
	if k := r.Header.Get("x-goog-api-key"); k != "" {
		return strings.TrimSpace(k)
	}
	if k := r.URL.Query().Get("key"); k != "" {
		return strings.TrimSpace(k)
	}
	return ""
}

func writeJSONResp(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeOpenAIError(w http.ResponseWriter, status int, errType, msg string) {
	writeJSONResp(w, status, map[string]any{
		"error": map[string]any{
			"message": msg,
			"type":    errType,
		},
	})
}

func (p *poolServer) handleInternal(w http.ResponseWriter, r *http.Request) {
	if !p.checkInternalAuth(r) {
		writeOpenAIError(w, http.StatusUnauthorized, "authentication_error", "invalid internal token")
		return
	}
	switch {
	case r.URL.Path == "/_internal/status" || r.URL.Path == "/_pool/status" || r.URL.Path == "/_router/status":
		now := time.Now()
		writeJSONResp(w, http.StatusOK, map[string]any{
			"service":     "ai-pool",
			"aistudio":    p.ai.snapshot(now),
			"antigravity": p.agy.snapshot(now),
			"gpt":         p.gpt.snapshot(now),
			"key_count":   len(p.store.listKeys()),
			"fallbacks":   len(p.store.listFallbacks()),
		})
	case r.URL.Path == "/_internal/metrics":
		now := time.Now()
		toTime := now
		fromTime := now.Add(-24 * time.Hour)
		if f := strings.TrimSpace(r.URL.Query().Get("from")); f != "" {
			if t, err := time.Parse(time.RFC3339, f); err == nil {
				fromTime = t
			}
		}
		if tStr := strings.TrimSpace(r.URL.Query().Get("to")); tStr != "" {
			if t, err := time.Parse(time.RFC3339, tStr); err == nil {
				toTime = t
			}
		}
		writeJSONResp(w, http.StatusOK, p.store.queryMetrics(fromTime, toTime))
	case r.URL.Path == "/_internal/logs":
		lim, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		errOnly := r.URL.Query().Get("errors_only") == "1"
		writeJSONResp(w, http.StatusOK, map[string]any{
			"logs": p.store.queryLogs(lim, errOnly),
		})
	case r.URL.Path == "/_internal/keys":
		switch r.Method {
		case http.MethodGet:
			writeJSONResp(w, http.StatusOK, map[string]any{"keys": p.store.listKeys()})
		case http.MethodPost:
			var in VirtualKey
			in.Enabled = true
			if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
				writeJSONResp(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			created, err := p.store.createKey(in)
			if err != nil {
				writeJSONResp(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "key": created})
		case http.MethodPut:
			var in VirtualKey
			if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
				writeJSONResp(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			if err := p.store.updateKey(in); err != nil {
				writeJSONResp(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{"ok": true})
		case http.MethodDelete:
			id := r.URL.Query().Get("id")
			if err := p.store.deleteKey(id); err != nil {
				writeJSONResp(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{"ok": true})
		default:
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		}
	case r.URL.Path == "/_internal/fallbacks":
		switch r.Method {
		case http.MethodGet:
			fbs := p.store.listFallbacks()
			// Mask API keys for display unless full=1
			if r.URL.Query().Get("full") != "1" {
				for i := range fbs {
					if len(fbs[i].APIKey) > 10 {
						fbs[i].APIKey = fbs[i].APIKey[:6] + "..." + fbs[i].APIKey[len(fbs[i].APIKey)-4:]
					}
				}
			}
			writeJSONResp(w, http.StatusOK, map[string]any{"fallbacks": fbs})
		case http.MethodPost, http.MethodPut:
			var in FallbackUpstream
			if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
				writeJSONResp(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			saved, err := p.store.upsertFallback(in)
			if err != nil {
				writeJSONResp(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "fallback": saved})
		case http.MethodDelete:
			id := r.URL.Query().Get("id")
			if err := p.store.deleteFallback(id); err != nil {
				writeJSONResp(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{"ok": true})
		default:
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		}
	default:
		http.NotFound(w, r)
	}
}

func (p *poolServer) handleMergedModels(w http.ResponseWriter, r *http.Request, vk *VirtualKey) {
	for _, b := range []*backend{p.ai, p.agy, p.gpt} {
		b.mu.RLock()
		empty := len(b.rawModels) == 0
		b.mu.RUnlock()
		if empty {
			p.refreshBackendModels(b)
		}
	}

	seen := make(map[string]json.RawMessage)
	ids := make([]string, 0, 128)
	addFrom := func(b *backend) {
		b.mu.RLock()
		defer b.mu.RUnlock()
		for _, raw := range b.rawModels {
			var item struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(raw, &item) == nil && item.ID != "" {
				if vk != nil && !matchModelAllowed(vk.AllowedModels, item.ID) {
					continue
				}
				if _, exists := seen[item.ID]; !exists {
					seen[item.ID] = raw
					ids = append(ids, item.ID)
				}
			}
		}
	}
	addFrom(p.ai)
	addFrom(p.agy)
	addFrom(p.gpt)
	sort.Strings(ids)

	merged := make([]json.RawMessage, 0, len(ids))
	for _, id := range ids {
		merged = append(merged, seen[id])
	}
	writeJSONResp(w, http.StatusOK, map[string]any{
		"object": "list",
		"data":   merged,
	})
}

func extractModel(r *http.Request, body []byte) string {
	if strings.Contains(r.URL.Path, "/models/") {
		idx := strings.Index(r.URL.Path, "/models/")
		rest := r.URL.Path[idx+len("/models/"):]
		if colon := strings.IndexByte(rest, ':'); colon > 0 {
			return rest[:colon]
		}
		if slash := strings.IndexByte(rest, '/'); slash > 0 {
			return rest[:slash]
		}
		if rest != "" {
			return rest
		}
	}
	if len(body) > 0 {
		var meta struct {
			Model string `json:"model"`
		}
		if json.Unmarshal(body, &meta) == nil && meta.Model != "" {
			return meta.Model
		}
	}
	return ""
}

func (p *poolServer) pickAndAcquire(r *http.Request, model string) (primary *backend, backup *backend) {
	p.pickMu.Lock()
	defer p.pickMu.Unlock()

	if strings.HasPrefix(r.URL.Path, "/v1/responses") {
		p.gpt.inflight.Add(1)
		return p.gpt, nil
	}

	aiOK := p.ai.supportsModel(model)
	agyOK := p.agy.supportsModel(model)
	gptOK := p.gpt.supportsModel(model)

	if strings.HasPrefix(r.URL.Path, "/v1/images/") || strings.HasPrefix(r.URL.Path, "/v1/audio/") {
		aiOK = true
		agyOK = false
		gptOK = false
	}
	if gptOK && !aiOK && !agyOK {
		p.gpt.inflight.Add(1)
		return p.gpt, nil
	}
	if !aiOK && !agyOK {
		if isGPTFallbackModel(model) {
			p.gpt.inflight.Add(1)
			return p.gpt, nil
		}
		aiOK = true
		agyOK = true
	}

	var candidates []*backend
	if aiOK {
		candidates = append(candidates, p.ai)
	}
	if agyOK {
		candidates = append(candidates, p.agy)
	}
	if len(candidates) == 1 {
		primary = candidates[0]
		primary.inflight.Add(1)
		return primary, nil
	}

	now := time.Now()
	aiCool, aiUntil := p.ai.isCooling(model, now)
	agyCool, agyUntil := p.agy.isCooling(model, now)

	switch {
	case !aiCool && agyCool:
		primary, backup = p.ai, p.agy
	case aiCool && !agyCool:
		primary, backup = p.agy, p.ai
	case aiCool && agyCool:
		if agyUntil.Before(aiUntil) {
			primary, backup = p.agy, p.ai
		} else {
			primary, backup = p.ai, p.agy
		}
	default:
		aiIn := float64(p.ai.inflight.Load())
		agyIn := float64(p.agy.inflight.Load())
		aiBase, aiMax := p.ai.capacitiesForModel(model)
		agyBase, agyMax := p.agy.capacitiesForModel(model)

		if aiIn < aiBase || agyIn < agyBase {
			if (agyIn / agyBase) < (aiIn / aiBase) {
				primary, backup = p.agy, p.ai
			} else {
				primary, backup = p.ai, p.agy
			}
		} else if agyIn < agyMax {
			primary, backup = p.agy, p.ai
		} else {
			if (agyIn / agyMax) < (aiIn / aiMax) {
				primary, backup = p.agy, p.ai
			} else {
				primary, backup = p.ai, p.agy
			}
		}
	}

	primary.inflight.Add(1)
	return primary, backup
}

func parseCooldown(status int, hdr http.Header, body []byte) time.Duration {
	if status != http.StatusTooManyRequests {
		return defaultErrorCooldown
	}
	if ra := hdr.Get("Retry-After"); ra != "" {
		if secs, err := time.ParseDuration(ra + "s"); err == nil && secs > 0 {
			return clamp(secs, min429Cooldown, max429Cooldown)
		}
	}
	if m := earliestAvailableRe.FindSubmatch(body); len(m) == 2 {
		if ts, err := time.Parse(time.RFC3339, string(m[1])); err == nil {
			if d := time.Until(ts); d > 0 {
				return clamp(d, min429Cooldown, max429Cooldown)
			}
		}
	}
	return default429Cooldown
}

func clamp(d, lo, hi time.Duration) time.Duration {
	if d < lo {
		return lo
	}
	if d > hi {
		return hi
	}
	return d
}

var hopHeaders = map[string]bool{
	"Connection":          true,
	"Keep-Alive":          true,
	"Proxy-Authenticate":  true,
	"Proxy-Authorization": true,
	"Te":                  true,
	"Trailers":            true,
	"Transfer-Encoding":   true,
	"Upgrade":             true,
}

func copyHeaders(dst, src http.Header) {
	for k, vv := range src {
		if hopHeaders[http.CanonicalHeaderKey(k)] {
			continue
		}
		for _, v := range vv {
			dst.Add(k, v)
		}
	}
}

func isRetryable(code int) bool {
	return code == http.StatusTooManyRequests ||
		code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable ||
		code == http.StatusGatewayTimeout
}

func sanitizeRawQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return ""
	}
	q.Del("key")
	return q.Encode()
}

func stripSensitiveClientHeaders(h http.Header) {
	h.Del("Authorization")
	h.Del("x-api-key")
	h.Del("x-goog-api-key")
	h.Del("Cookie")
	h.Del("X-Internal-Token")
}

func isAllowedUpstreamPath(rawPath string) bool {
	if rawPath == "" {
		return false
	}
	clean := path.Clean(rawPath)
	return clean == "/v1" || strings.HasPrefix(clean, "/v1/") ||
		clean == "/v1beta" || strings.HasPrefix(clean, "/v1beta/")
}

func (p *poolServer) doAttempt(ctx context.Context, b *backend, orig *http.Request, model string, body []byte) (*http.Response, error) {
	u := *b.targetURL
	u.Path = path.Clean(orig.URL.Path)
	u.RawPath = ""
	u.RawQuery = sanitizeRawQuery(orig.URL.RawQuery)

	effBody := p.rewriteBodyForBackend(b.name, model, body)
	if b.name == "gpt" {
		effBody = ensureStreamUsageOption(orig.URL.Path, effBody)
	}
	var bodyReader io.Reader
	if len(effBody) > 0 {
		bodyReader = bytes.NewReader(effBody)
	}
	outReq, err := http.NewRequestWithContext(ctx, orig.Method, u.String(), bodyReader)
	if err != nil {
		return nil, err
	}
	copyHeaders(outReq.Header, orig.Header)
	outReq.Header.Del("Cookie")
	outReq.Header.Del("X-Internal-Token")
	// Always authenticate upstream with internal shared upstream key
	outReq.Header.Set("Authorization", "Bearer "+p.cfg.UpstreamAPIKey)
	if outReq.Header.Get("x-api-key") != "" {
		outReq.Header.Set("x-api-key", p.cfg.UpstreamAPIKey)
	}
	if outReq.Header.Get("x-goog-api-key") != "" {
		outReq.Header.Set("x-goog-api-key", p.cfg.UpstreamAPIKey)
	}
	outReq.Header.Del("Content-Length")
	outReq.Host = b.targetURL.Host
	if len(effBody) > 0 {
		outReq.ContentLength = int64(len(effBody))
	}

	b.totalReqs.Add(1)
	client := &http.Client{
		Transport: b.transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return client.Do(outReq)
}

func (p *poolServer) doFallbackAttempt(ctx context.Context, fb *FallbackUpstream, orig *http.Request, model string, body []byte) (*http.Response, error) {
	baseU, err := url.Parse(fb.BaseURL)
	if err != nil {
		return nil, err
	}
	targetPath := path.Clean(orig.URL.Path)
	if strings.HasSuffix(baseU.Path, "/v1") && strings.HasPrefix(targetPath, "/v1/") {
		baseU.Path = strings.TrimSuffix(baseU.Path, "/v1") + targetPath
	} else {
		baseU.Path = strings.TrimRight(baseU.Path, "/") + targetPath
	}
	baseU.RawQuery = sanitizeRawQuery(orig.URL.RawQuery)

	effBody := ensureStreamUsageOption(orig.URL.Path, body)
	if mapped, ok := fb.ModelMap[model]; ok && mapped != "" && len(effBody) > 0 {
		var obj map[string]any
		if json.Unmarshal(effBody, &obj) == nil {
			obj["model"] = mapped
			if out, err := json.Marshal(obj); err == nil {
				effBody = out
			}
		}
	}
	var bodyReader io.Reader
	if len(effBody) > 0 {
		bodyReader = bytes.NewReader(effBody)
	}
	outReq, err := http.NewRequestWithContext(ctx, orig.Method, baseU.String(), bodyReader)
	if err != nil {
		return nil, err
	}
	copyHeaders(outReq.Header, orig.Header)
	stripSensitiveClientHeaders(outReq.Header)
	if fb.APIKey != "" {
		outReq.Header.Set("Authorization", "Bearer "+fb.APIKey)
	}
	outReq.Header.Del("Content-Length")
	outReq.Host = baseU.Host
	if len(effBody) > 0 {
		outReq.ContentLength = int64(len(effBody))
	}
	return p.fbClient.Do(outReq)
}

func (p *poolServer) streamAndLog(w http.ResponseWriter, resp *http.Response, vk *VirtualKey, backendName, model, reqPath string, failover bool, start time.Time) {
	copyHeaders(w.Header(), resp.Header)
	w.Header().Set("X-Pool-Backend", backendName)
	if failover {
		w.Header().Set("X-Pool-Failover", "true")
	} else {
		w.Header().Set("X-Pool-Failover", "false")
	}
	w.WriteHeader(resp.StatusCode)

	flusher, _ := w.(http.Flusher)
	si := newStreamUsageInspector(resp.Header.Get("Content-Type"), start)
	copyStreamingInspect(w, flusher, resp.Body, si)
	ttft, dur, usage, snippet := si.finalize(resp.StatusCode)

	kid, kname := "", ""
	if vk != nil {
		kid, kname = vk.ID, vk.Name
	}
	go p.store.recordRequest(RequestRecord{
		TS:              start.UnixMilli(),
		KeyID:           kid,
		KeyName:         kname,
		Backend:         backendName,
		Model:           model,
		Path:            reqPath,
		Status:          resp.StatusCode,
		TTFTMs:          ttft,
		DurationMs:      dur,
		InputTokens:     usage.Input,
		ReasoningTokens: usage.Reasoning,
		OutputTokens:    usage.Output,
		TotalTokens:     usage.Total,
		CostUSD:         estimateModelCostUSD(model, usage),
		Failover:        failover,
		ErrorSnippet:    snippet,
	})
}

func (p *poolServer) recordFailure(vk *VirtualKey, backendName, model, reqPath string, status int, failover bool, start time.Time, snippet string) {
	if len(snippet) > 320 {
		snippet = snippet[:320]
	}
	kid, kname := "", ""
	if vk != nil {
		kid, kname = vk.ID, vk.Name
	}
	dur := time.Since(start).Milliseconds()
	go p.store.recordRequest(RequestRecord{
		TS:           start.UnixMilli(),
		KeyID:        kid,
		KeyName:      kname,
		Backend:      backendName,
		Model:        model,
		Path:         reqPath,
		Status:       status,
		TTFTMs:       dur,
		DurationMs:   dur,
		Failover:     failover,
		ErrorSnippet: strings.TrimSpace(snippet),
	})
}

func (p *poolServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/" || r.URL.Path == "/healthz" {
		writeJSONResp(w, http.StatusOK, map[string]any{
			"service": "ai-pool",
			"status":  "ok",
		})
		return
	}

	// Strictly isolated internal admin/telemetry routes (NEVER accept client proxy API keys)
	if strings.HasPrefix(r.URL.Path, "/_internal/") || r.URL.Path == "/_pool/status" || r.URL.Path == "/_router/status" {
		p.handleInternal(w, r)
		return
	}

	// Enforce explicit upstream path allowlist (/v1/* and /v1beta/*)
	if !isAllowedUpstreamPath(r.URL.Path) {
		writeOpenAIError(w, http.StatusNotFound, "invalid_request_error", "unsupported path")
		return
	}

	// Virtual key authentication
	clientKey := extractClientAPIKey(r)
	vk, ok := p.store.lookupKey(clientKey)
	if !ok {
		writeOpenAIError(w, http.StatusUnauthorized, "authentication_error", "invalid or disabled api key")
		return
	}

	if r.URL.Path == "/v1/models" && r.Method == http.MethodGet {
		p.handleMergedModels(w, r, vk)
		return
	}

	reqStart := time.Now()
	var body []byte
	if r.Body != nil {
		data, err := io.ReadAll(io.LimitReader(r.Body, maxRetryBodySize+1))
		r.Body.Close()
		if err != nil {
			writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", "failed to read request body: "+err.Error())
			return
		}
		if len(data) > maxRetryBodySize {
			writeOpenAIError(w, http.StatusRequestEntityTooLarge, "invalid_request_error", "request body exceeds 32MiB pool buffer limit")
			return
		}
		body = data
	}

	model := extractModel(r, body)
	if code, msg := p.store.checkAndConsumeKey(vk, model); code != 0 {
		errType := "rate_limit_error"
		if code == http.StatusForbidden {
			errType = "permission_error"
		}
		p.recordFailure(vk, "policy", model, r.URL.Path, code, false, reqStart, msg)
		writeOpenAIError(w, code, errType, msg)
		return
	}

	primary, backup := p.pickAndAcquire(r, model)
	primaryReleased := false
	defer func() {
		if !primaryReleased {
			primary.inflight.Add(-1)
		}
	}()

	resp, err := p.doAttempt(r.Context(), primary, r, model, body)
	if err == nil && !isRetryable(resp.StatusCode) {
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			primary.clearCooldown(model)
		}
		defer resp.Body.Close()
		p.streamAndLog(w, resp, vk, primary.name, model, r.URL.Path, false, reqStart)
		return
	}

	var primaryStatus int
	var primaryHdr http.Header
	var primaryErrBody []byte
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		primary.totalErrors.Add(1)
		primary.setCooldown(model, defaultErrorCooldown)
	} else {
		primaryStatus = resp.StatusCode
		primaryHdr = resp.Header.Clone()
		primaryErrBody, _ = io.ReadAll(io.LimitReader(resp.Body, maxFailoverErrorSample))
		resp.Body.Close()
		if primaryStatus == http.StatusTooManyRequests {
			primary.total429.Add(1)
		} else {
			primary.totalErrors.Add(1)
		}
		cd := parseCooldown(primaryStatus, primaryHdr, primaryErrBody)
		primary.setCooldown(model, cd)
		log.Printf("[ai-pool] %s HTTP %d (model=%s, key=%s), cooldown %ds", primary.name, primaryStatus, model, vk.Name, int(cd.Seconds()))
	}

	primary.inflight.Add(-1)
	primaryReleased = true

	// Try backup built-in pool
	if backup != nil && r.Context().Err() == nil {
		backup.inflight.Add(1)
		primary.totalFailover.Add(1)
		log.Printf("[ai-pool] failover: %s -> %s (model=%s)", primary.name, backup.name, model)

		bResp, bErr := p.doAttempt(r.Context(), backup, r, model, body)
		if bErr == nil && !isRetryable(bResp.StatusCode) {
			defer backup.inflight.Add(-1)
			defer bResp.Body.Close()
			if bResp.StatusCode >= 200 && bResp.StatusCode < 300 {
				backup.clearCooldown(model)
			}
			p.streamAndLog(w, bResp, vk, backup.name, model, r.URL.Path, true, reqStart)
			return
		}
		if bErr == nil {
			bBody, _ := io.ReadAll(io.LimitReader(bResp.Body, maxFailoverErrorSample))
			bResp.Body.Close()
			if bResp.StatusCode == http.StatusTooManyRequests {
				backup.total429.Add(1)
			} else {
				backup.totalErrors.Add(1)
			}
			backup.setCooldown(model, parseCooldown(bResp.StatusCode, bResp.Header, bBody))
			primaryStatus = bResp.StatusCode
			primaryHdr = bResp.Header.Clone()
			primaryErrBody = bBody
			err = nil
		} else if r.Context().Err() == nil {
			backup.totalErrors.Add(1)
			backup.setCooldown(model, defaultErrorCooldown)
			log.Printf("[ai-pool] backup %s failed (model=%s): %v", backup.name, model, bErr)
		}
		backup.inflight.Add(-1)
	}

	// Try pluggable external fallback upstreams (OpenRouter / DeepSeek / Official API / Ollama)
	if r.Context().Err() == nil {
		for _, fb := range p.store.matchingFallbacks(model) {
			log.Printf("[ai-pool] external fallback: %s -> fallback:%s (model=%s)", primary.name, fb.Name, model)
			fResp, fErr := p.doFallbackAttempt(r.Context(), fb, r, model, body)
			if fErr != nil {
				log.Printf("[ai-pool] fallback:%s error: %v", fb.Name, fErr)
				continue
			}
			if !isRetryable(fResp.StatusCode) {
				defer fResp.Body.Close()
				p.streamAndLog(w, fResp, vk, "fallback:"+fb.Name, model, r.URL.Path, true, reqStart)
				return
			}
			io.Copy(io.Discard, io.LimitReader(fResp.Body, maxFailoverErrorSample))
			fResp.Body.Close()
		}
	}

	if err != nil {
		p.recordFailure(vk, primary.name, model, r.URL.Path, http.StatusBadGateway, false, reqStart, err.Error())
		writeOpenAIError(w, http.StatusBadGateway, "upstream_error", fmt.Sprintf("ai-pool upstream error (%s): %v", primary.name, err))
		return
	}
	p.recordFailure(vk, primary.name, model, r.URL.Path, primaryStatus, false, reqStart, string(primaryErrBody))
	copyHeaders(w.Header(), primaryHdr)
	w.Header().Set("X-Pool-Backend", primary.name)
	w.Header().Set("X-Pool-Failover", "false")
	w.WriteHeader(primaryStatus)
	_, _ = w.Write(primaryErrBody)
}

func main() {
	cfg, err := loadPoolConfig()
	if err != nil {
		log.Fatalf("[ai-pool] config error: %v", err)
	}
	store, err := openPoolStore(cfg.DataDir, cfg.SeedKeys, cfg.Fallbacks)
	if err != nil {
		log.Fatalf("[ai-pool] store error: %v", err)
	}
	defer store.db.Close()

	srv := &http.Server{
		Addr:    cfg.Listen,
		Handler: newPoolServer(cfg, store),
	}
	log.Printf("[ai-pool] listening on %s (AI Studio=%s | AGY=%s | GPT=%s | keys=%d | fallbacks=%d)",
		cfg.Listen, cfg.AIStudioURL, cfg.AGYURL, cfg.GPTURL, len(store.listKeys()), len(store.listFallbacks()))
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("[ai-pool] listen error: %v", err)
	}
}

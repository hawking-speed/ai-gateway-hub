package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

type VirtualKey struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Key             string `json:"key"`
	Enabled         bool   `json:"enabled"`
	AllowedModels   string `json:"allowed_models"`
	RPMLimit        int    `json:"rpm_limit"`
	DailyReqLimit   int    `json:"daily_req_limit"`
	DailyTokenLimit int64  `json:"daily_token_limit"`
	Note            string `json:"note"`
	CreatedAt       string `json:"created_at"`
	LastUsedAt      string `json:"last_used_at"`
	TodayReqs       int    `json:"today_reqs"`
	TodayTokens     int64  `json:"today_tokens"`
}

type FallbackUpstream struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	BaseURL       string            `json:"base_url"`
	APIKey        string            `json:"api_key"`
	ModelPrefixes string            `json:"model_prefixes"`
	ModelMap      map[string]string `json:"model_map"`
	Enabled       bool              `json:"enabled"`
	Priority      int               `json:"priority"`
}

type RequestRecord struct {
	TS              int64   `json:"ts"`
	KeyID           string  `json:"key_id"`
	KeyName         string  `json:"key_name"`
	Backend         string  `json:"backend"`
	Model           string  `json:"model"`
	Path            string  `json:"path"`
	Status          int     `json:"status"`
	TTFTMs          int64   `json:"ttft_ms"`
	DurationMs      int64   `json:"duration_ms"`
	InputTokens     int64   `json:"input_tokens"`
	ReasoningTokens int64   `json:"reasoning_tokens"`
	OutputTokens    int64   `json:"output_tokens"`
	TotalTokens     int64   `json:"total_tokens"`
	CostUSD         float64 `json:"cost_usd"`
	Failover        bool    `json:"failover"`
	ErrorSnippet    string  `json:"error_snippet,omitempty"`
}

type keyUsageDay struct {
	day    string
	reqs   int
	tokens int64
	rpmWin []int64
}

type poolStore struct {
	db *sql.DB

	mu        sync.RWMutex
	keysByVal map[string]*VirtualKey
	keysByID  map[string]*VirtualKey
	keyUsage  map[string]*keyUsageDay
	fallbacks []*FallbackUpstream
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func openPoolStore(dataDir string, seeds []seedKeyConfig, seedFallbacks []fallbackConfig) (*poolStore, error) {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dataDir, "pool.db")
	db, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite single-writer best practice

	schema := `
CREATE TABLE IF NOT EXISTS virtual_keys (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	key_plain TEXT UNIQUE NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	allowed_models TEXT NOT NULL DEFAULT '',
	rpm_limit INTEGER NOT NULL DEFAULT 0,
	daily_req_limit INTEGER NOT NULL DEFAULT 0,
	daily_token_limit INTEGER NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	last_used_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS fallback_upstreams (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	base_url TEXT NOT NULL,
	api_key TEXT NOT NULL,
	model_prefixes TEXT NOT NULL DEFAULT '*',
	model_map TEXT NOT NULL DEFAULT '{}',
	enabled INTEGER NOT NULL DEFAULT 1,
	priority INTEGER NOT NULL DEFAULT 10
);
CREATE TABLE IF NOT EXISTS request_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts INTEGER NOT NULL,
	key_id TEXT NOT NULL DEFAULT '',
	key_name TEXT NOT NULL DEFAULT '',
	backend TEXT NOT NULL,
	model TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL DEFAULT '',
	status INTEGER NOT NULL,
	ttft_ms INTEGER NOT NULL DEFAULT 0,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	input_tokens INTEGER NOT NULL DEFAULT 0,
	reasoning_tokens INTEGER NOT NULL DEFAULT 0,
	output_tokens INTEGER NOT NULL DEFAULT 0,
	total_tokens INTEGER NOT NULL DEFAULT 0,
	cost_usd REAL NOT NULL DEFAULT 0,
	failover INTEGER NOT NULL DEFAULT 0,
	error_snippet TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_req_ts ON request_logs(ts);
CREATE INDEX IF NOT EXISTS idx_req_backend_ts ON request_logs(backend, ts);
CREATE INDEX IF NOT EXISTS idx_req_key_ts ON request_logs(key_id, ts);
CREATE INDEX IF NOT EXISTS idx_req_status_ts ON request_logs(status, ts);
`
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("init sqlite schema: %w", err)
	}
	_ = os.Chmod(dbPath, 0600)

	st := &poolStore{
		db:        db,
		keysByVal: make(map[string]*VirtualKey),
		keysByID:  make(map[string]*VirtualKey),
		keyUsage:  make(map[string]*keyUsageDay),
	}

	// Seed virtual keys only if table is empty
	var cnt int
	if err := db.QueryRow(`SELECT COUNT(*) FROM virtual_keys`).Scan(&cnt); err == nil && cnt == 0 {
		nowStr := time.Now().Format(time.RFC3339)
		for _, sk := range seeds {
			if strings.TrimSpace(sk.Key) == "" {
				continue
			}
			id := sk.ID
			if id == "" {
				id = "key_" + randomHex(6)
			}
			name := sk.Name
			if name == "" {
				name = id
			}
			_, _ = db.Exec(
				`INSERT OR IGNORE INTO virtual_keys(id,name,key_plain,enabled,allowed_models,rpm_limit,daily_req_limit,daily_token_limit,note,created_at) VALUES(?,?,?,1,?,?,?,?,?,?)`,
				id, name, sk.Key, sk.AllowedModels, sk.RPMLimit, sk.DailyReqLimit, sk.DailyTokenLimit, sk.Note, nowStr,
			)
		}
	}

	// Seed fallbacks only if table is empty
	var fbCnt int
	if err := db.QueryRow(`SELECT COUNT(*) FROM fallback_upstreams`).Scan(&fbCnt); err == nil && fbCnt == 0 {
		for _, fb := range seedFallbacks {
			if strings.TrimSpace(fb.BaseURL) == "" {
				continue
			}
			id := fb.ID
			if id == "" {
				id = "fb_" + randomHex(6)
			}
			mm, _ := json.Marshal(fb.ModelMap)
			en := 0
			if fb.Enabled {
				en = 1
			}
			_, _ = db.Exec(
				`INSERT OR IGNORE INTO fallback_upstreams(id,name,base_url,api_key,model_prefixes,model_map,enabled,priority) VALUES(?,?,?,?,?,?,?,?)`,
				id, fb.Name, strings.TrimRight(fb.BaseURL, "/"), fb.APIKey, fb.ModelPrefixes, string(mm), en, fb.Priority,
			)
		}
	}

	if err := st.reloadKeys(); err != nil {
		db.Close()
		return nil, err
	}
	if err := st.reloadFallbacks(); err != nil {
		db.Close()
		return nil, err
	}
	st.loadTodayKeyUsage()
	go st.pruneLoop()
	return st, nil
}

func (s *poolStore) pruneLoop() {
	ticker := time.NewTicker(12 * time.Hour)
	defer ticker.Stop()
	for range ticker.C {
		cutoff := time.Now().AddDate(0, 0, -90).UnixMilli()
		if _, err := s.db.Exec(`DELETE FROM request_logs WHERE ts < ?`, cutoff); err != nil {
			log.Printf("[store] prune error: %v", err)
		}
	}
}

func (s *poolStore) reloadKeys() error {
	rows, err := s.db.Query(`SELECT id,name,key_plain,enabled,allowed_models,rpm_limit,daily_req_limit,daily_token_limit,note,created_at,last_used_at FROM virtual_keys ORDER BY created_at ASC`)
	if err != nil {
		return err
	}
	defer rows.Close()

	byVal := make(map[string]*VirtualKey)
	byID := make(map[string]*VirtualKey)
	for rows.Next() {
		var vk VirtualKey
		var en int
		if err := rows.Scan(&vk.ID, &vk.Name, &vk.Key, &en, &vk.AllowedModels, &vk.RPMLimit, &vk.DailyReqLimit, &vk.DailyTokenLimit, &vk.Note, &vk.CreatedAt, &vk.LastUsedAt); err != nil {
			continue
		}
		vk.Enabled = en != 0
		cp := vk
		byVal[cp.Key] = &cp
		byID[cp.ID] = &cp
	}
	s.mu.Lock()
	s.keysByVal = byVal
	s.keysByID = byID
	s.mu.Unlock()
	return nil
}

func (s *poolStore) loadTodayKeyUsage() {
	now := time.Now()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	dayStr := dayStart.Format("2006-01-02")
	rows, err := s.db.Query(`SELECT key_id, COUNT(*), COALESCE(SUM(total_tokens), 0) FROM request_logs WHERE ts >= ? AND key_id != '' GROUP BY key_id`, dayStart.UnixMilli())
	if err != nil {
		return
	}
	defer rows.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	for rows.Next() {
		var kid string
		var reqs int
		var toks int64
		if rows.Scan(&kid, &reqs, &toks) == nil {
			s.keyUsage[kid] = &keyUsageDay{day: dayStr, reqs: reqs, tokens: toks}
		}
	}
}

func (s *poolStore) reloadFallbacks() error {
	rows, err := s.db.Query(`SELECT id,name,base_url,api_key,model_prefixes,model_map,enabled,priority FROM fallback_upstreams ORDER BY priority DESC, name ASC`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var list []*FallbackUpstream
	for rows.Next() {
		var fb FallbackUpstream
		var mmRaw string
		var en int
		if err := rows.Scan(&fb.ID, &fb.Name, &fb.BaseURL, &fb.APIKey, &fb.ModelPrefixes, &mmRaw, &en, &fb.Priority); err != nil {
			continue
		}
		fb.Enabled = en != 0
		_ = json.Unmarshal([]byte(mmRaw), &fb.ModelMap)
		if fb.ModelMap == nil {
			fb.ModelMap = map[string]string{}
		}
		cp := fb
		list = append(list, &cp)
	}
	s.mu.Lock()
	s.fallbacks = list
	s.mu.Unlock()
	return nil
}

func (s *poolStore) lookupKey(raw string) (*VirtualKey, bool) {
	if raw == "" {
		return nil, false
	}
	s.mu.RLock()
	vk, ok := s.keysByVal[raw]
	s.mu.RUnlock()
	if !ok || !vk.Enabled {
		return nil, false
	}
	cp := *vk
	return &cp, true
}

func matchModelAllowed(allowedCSV, model string) bool {
	allowedCSV = strings.TrimSpace(allowedCSV)
	if allowedCSV == "" || allowedCSV == "*" || model == "" {
		return true
	}
	lowM := strings.ToLower(strings.TrimSpace(model))
	for _, pat := range strings.Split(allowedCSV, ",") {
		p := strings.ToLower(strings.TrimSpace(pat))
		if p == "" {
			continue
		}
		if p == "*" || p == lowM {
			return true
		}
		if strings.HasSuffix(p, "*") {
			if strings.HasPrefix(lowM, strings.TrimSuffix(p, "*")) {
				return true
			}
		} else if strings.HasPrefix(lowM, p) {
			return true
		}
	}
	return false
}

// checkAndConsumeKey enforces model whitelist, RPM, and daily req/token quotas.
func (s *poolStore) checkAndConsumeKey(vk *VirtualKey, model string) (int, string) {
	if vk == nil {
		return 0, ""
	}
	if !matchModelAllowed(vk.AllowedModels, model) {
		return 403, fmt.Sprintf("key %q is not permitted to use model %q", vk.Name, model)
	}
	now := time.Now()
	nowMs := now.UnixMilli()
	dayStr := now.Format("2006-01-02")

	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.keyUsage[vk.ID]
	if u == nil || u.day != dayStr {
		u = &keyUsageDay{day: dayStr}
		s.keyUsage[vk.ID] = u
	}
	if vk.DailyReqLimit > 0 && u.reqs >= vk.DailyReqLimit {
		return 429, fmt.Sprintf("key %q reached daily request limit (%d)", vk.Name, vk.DailyReqLimit)
	}
	if vk.DailyTokenLimit > 0 && u.tokens >= vk.DailyTokenLimit {
		return 429, fmt.Sprintf("key %q reached daily token limit (%d)", vk.Name, vk.DailyTokenLimit)
	}
	if vk.RPMLimit > 0 {
		cutoff := nowMs - 60_000
		kept := u.rpmWin[:0]
		for _, t := range u.rpmWin {
			if t >= cutoff {
				kept = append(kept, t)
			}
		}
		if len(kept) >= vk.RPMLimit {
			u.rpmWin = kept
			return 429, fmt.Sprintf("key %q exceeded RPM limit (%d/min)", vk.Name, vk.RPMLimit)
		}
		u.rpmWin = append(kept, nowMs)
	}
	u.reqs++
	return 0, ""
}

func (s *poolStore) recordRequest(rec RequestRecord) {
	if rec.TS == 0 {
		rec.TS = time.Now().UnixMilli()
	}
	if rec.KeyID != "" && rec.TotalTokens > 0 {
		dayStr := time.Now().Format("2006-01-02")
		s.mu.Lock()
		u := s.keyUsage[rec.KeyID]
		if u == nil || u.day != dayStr {
			u = &keyUsageDay{day: dayStr}
			s.keyUsage[rec.KeyID] = u
		}
		u.tokens += rec.TotalTokens
		s.mu.Unlock()
	}
	fo := 0
	if rec.Failover {
		fo = 1
	}
	_, err := s.db.Exec(
		`INSERT INTO request_logs(ts,key_id,key_name,backend,model,path,status,ttft_ms,duration_ms,input_tokens,reasoning_tokens,output_tokens,total_tokens,cost_usd,failover,error_snippet)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		rec.TS, rec.KeyID, rec.KeyName, rec.Backend, rec.Model, rec.Path, rec.Status,
		rec.TTFTMs, rec.DurationMs, rec.InputTokens, rec.ReasoningTokens, rec.OutputTokens, rec.TotalTokens,
		rec.CostUSD, fo, rec.ErrorSnippet,
	)
	if err != nil {
		log.Printf("[store] insert request_log error: %v", err)
	}
	if rec.KeyID != "" {
		nowStr := time.Now().Format(time.RFC3339)
		_, _ = s.db.Exec(`UPDATE virtual_keys SET last_used_at = ? WHERE id = ?`, nowStr, rec.KeyID)
		s.mu.Lock()
		if vk, ok := s.keysByID[rec.KeyID]; ok {
			vk.LastUsedAt = nowStr
		}
		s.mu.Unlock()
	}
}

func (s *poolStore) listKeys() []VirtualKey {
	dayStr := time.Now().Format("2006-01-02")
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]VirtualKey, 0, len(s.keysByID))
	for _, vk := range s.keysByID {
		cp := *vk
		if u := s.keyUsage[vk.ID]; u != nil && u.day == dayStr {
			cp.TodayReqs = u.reqs
			cp.TodayTokens = u.tokens
		}
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt < out[j].CreatedAt
	})
	return out
}

func (s *poolStore) createKey(in VirtualKey) (VirtualKey, error) {
	if strings.TrimSpace(in.Name) == "" {
		return VirtualKey{}, fmt.Errorf("name is required")
	}
	if in.ID == "" {
		in.ID = "key_" + randomHex(6)
	}
	if strings.TrimSpace(in.Key) == "" {
		in.Key = "sk-pool-" + randomHex(20)
	}
	in.CreatedAt = time.Now().Format(time.RFC3339)
	en := 1
	if !in.Enabled {
		en = 0
	}
	_, err := s.db.Exec(
		`INSERT INTO virtual_keys(id,name,key_plain,enabled,allowed_models,rpm_limit,daily_req_limit,daily_token_limit,note,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		in.ID, strings.TrimSpace(in.Name), strings.TrimSpace(in.Key), en, strings.TrimSpace(in.AllowedModels), in.RPMLimit, in.DailyReqLimit, in.DailyTokenLimit, strings.TrimSpace(in.Note), in.CreatedAt,
	)
	if err != nil {
		return VirtualKey{}, err
	}
	_ = s.reloadKeys()
	return in, nil
}

func (s *poolStore) updateKey(in VirtualKey) error {
	if in.ID == "" {
		return fmt.Errorf("id is required")
	}
	en := 0
	if in.Enabled {
		en = 1
	}
	_, err := s.db.Exec(
		`UPDATE virtual_keys SET name=?, enabled=?, allowed_models=?, rpm_limit=?, daily_req_limit=?, daily_token_limit=?, note=? WHERE id=?`,
		strings.TrimSpace(in.Name), en, strings.TrimSpace(in.AllowedModels), in.RPMLimit, in.DailyReqLimit, in.DailyTokenLimit, strings.TrimSpace(in.Note), in.ID,
	)
	if err != nil {
		return err
	}
	return s.reloadKeys()
}

func (s *poolStore) deleteKey(id string) error {
	if id == "" {
		return fmt.Errorf("id is required")
	}
	_, err := s.db.Exec(`DELETE FROM virtual_keys WHERE id=?`, id)
	if err != nil {
		return err
	}
	return s.reloadKeys()
}

func (s *poolStore) listFallbacks() []FallbackUpstream {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]FallbackUpstream, 0, len(s.fallbacks))
	for _, fb := range s.fallbacks {
		cp := *fb
		out = append(out, cp)
	}
	return out
}

func (s *poolStore) matchingFallbacks(model string) []*FallbackUpstream {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*FallbackUpstream
	for _, fb := range s.fallbacks {
		if !fb.Enabled || fb.BaseURL == "" {
			continue
		}
		if matchModelAllowed(fb.ModelPrefixes, model) {
			cp := *fb
			out = append(out, &cp)
		}
	}
	return out
}

func (s *poolStore) upsertFallback(fb FallbackUpstream) (FallbackUpstream, error) {
	if strings.TrimSpace(fb.Name) == "" || strings.TrimSpace(fb.BaseURL) == "" {
		return FallbackUpstream{}, fmt.Errorf("name and base_url are required")
	}
	if fb.ID == "" {
		fb.ID = "fb_" + randomHex(6)
	}
	fb.BaseURL = strings.TrimRight(strings.TrimSpace(fb.BaseURL), "/")
	if fb.ModelPrefixes == "" {
		fb.ModelPrefixes = "*"
	}
	if fb.ModelMap == nil {
		fb.ModelMap = map[string]string{}
	}
	mm, _ := json.Marshal(fb.ModelMap)
	en := 0
	if fb.Enabled {
		en = 1
	}
	_, err := s.db.Exec(
		`INSERT INTO fallback_upstreams(id,name,base_url,api_key,model_prefixes,model_map,enabled,priority) VALUES(?,?,?,?,?,?,?,?)
		 ON CONFLICT(id) DO UPDATE SET name=excluded.name, base_url=excluded.base_url, api_key=CASE WHEN excluded.api_key!='' THEN excluded.api_key ELSE fallback_upstreams.api_key END, model_prefixes=excluded.model_prefixes, model_map=excluded.model_map, enabled=excluded.enabled, priority=excluded.priority`,
		fb.ID, strings.TrimSpace(fb.Name), fb.BaseURL, strings.TrimSpace(fb.APIKey), strings.TrimSpace(fb.ModelPrefixes), string(mm), en, fb.Priority,
	)
	if err != nil {
		return FallbackUpstream{}, err
	}
	_ = s.reloadFallbacks()
	return fb, nil
}

func (s *poolStore) deleteFallback(id string) error {
	if id == "" {
		return fmt.Errorf("id is required")
	}
	_, err := s.db.Exec(`DELETE FROM fallback_upstreams WHERE id=?`, id)
	if err != nil {
		return err
	}
	return s.reloadFallbacks()
}

func percentileInt64(sorted []int64, p float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func (s *poolStore) queryMetrics(from, to time.Time) map[string]any {
	fromMs := from.UnixMilli()
	toMs := to.UnixMilli()
	span := to.Sub(from)
	bucketSec := int64(3600)
	if span <= 2*time.Hour {
		bucketSec = 300
	} else if span <= 6*time.Hour {
		bucketSec = 900
	} else if span <= 12*time.Hour {
		bucketSec = 1800
	} else if span > 10*24*time.Hour {
		bucketSec = 86400
	}
	bucketMs := bucketSec * 1000

	type aggTotals struct {
		Requests        int64   `json:"requests"`
		Succeeded       int64   `json:"succeeded"`
		Failed          int64   `json:"failed"`
		RateLimited     int64   `json:"rate_limited"`
		InputTokens     int64   `json:"input_tokens"`
		ReasoningTokens int64   `json:"reasoning_tokens"`
		OutputTokens    int64   `json:"output_tokens"`
		TotalTokens     int64   `json:"total_tokens"`
		CostUSD         float64 `json:"cost_usd"`
	}
	type bucketRow struct {
		At             string `json:"at"`
		Requests       int64  `json:"requests"`
		AITokens       int64  `json:"aistudio_tokens"`
		AGYTokens      int64  `json:"agy_tokens"`
		GPTTokens      int64  `json:"gpt_tokens"`
		FallbackTokens int64  `json:"fallback_tokens"`
		TotalTokens    int64  `json:"total_tokens"`
	}
	type modelRow struct {
		Backend     string  `json:"backend"`
		Model       string  `json:"key"`
		Requests    int64   `json:"requests"`
		TotalTokens int64   `json:"total_tokens"`
		CostUSD     float64 `json:"cost_usd"`
		AvgTTFTMs   int64   `json:"avg_ttft_ms"`
		ttftSum     int64
		ttftCnt     int64
	}
	type keyRow struct {
		KeyID       string  `json:"key_id"`
		KeyName     string  `json:"key_name"`
		Requests    int64   `json:"requests"`
		Succeeded   int64   `json:"succeeded"`
		Failed      int64   `json:"failed"`
		RateLimited int64   `json:"rate_limited"`
		TotalTokens int64   `json:"total_tokens"`
		CostUSD     float64 `json:"cost_usd"`
	}

	overall := &aggTotals{}
	byBackend := map[string]*aggTotals{
		"aistudio":    {},
		"antigravity": {},
		"gpt":         {},
		"fallback":    {},
	}
	buckets := map[int64]*bucketRow{}
	models := map[string]*modelRow{}
	keys := map[string]*keyRow{}
	errorCodes := map[string]int64{}
	var ttfts []int64
	var durs []int64

	rows, err := s.db.Query(
		`SELECT ts,key_id,key_name,backend,model,status,ttft_ms,duration_ms,input_tokens,reasoning_tokens,output_tokens,total_tokens,cost_usd
		 FROM request_logs WHERE ts >= ? AND ts <= ?`, fromMs, toMs,
	)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var ts, ttft, dur, inT, reasT, outT, totT int64
			var kid, kname, bname, model string
			var status int
			var cost float64
			if rows.Scan(&ts, &kid, &kname, &bname, &model, &status, &ttft, &dur, &inT, &reasT, &outT, &totT, &cost) != nil {
				continue
			}
			bCat := bname
			if strings.HasPrefix(bname, "fallback") {
				bCat = "fallback"
			}
			bt, ok := byBackend[bCat]
			if !ok {
				bt = &aggTotals{}
				byBackend[bCat] = bt
			}
			addTotals := func(t *aggTotals) {
				t.Requests++
				if status >= 200 && status < 300 {
					t.Succeeded++
				} else if status == 429 {
					t.RateLimited++
					t.Failed++
				} else {
					t.Failed++
				}
				t.InputTokens += inT
				t.ReasoningTokens += reasT
				t.OutputTokens += outT
				t.TotalTokens += totT
				t.CostUSD += cost
			}
			addTotals(overall)
			addTotals(bt)

			if status < 200 || status >= 300 {
				codeKey := fmt.Sprintf("%d", status)
				errorCodes[codeKey]++
			}
			if status >= 200 && status < 300 {
				if ttft > 0 {
					ttfts = append(ttfts, ttft)
				}
				if dur > 0 {
					durs = append(durs, dur)
				}
			}

			bts := (ts / bucketMs) * bucketMs
			br, ok := buckets[bts]
			if !ok {
				br = &bucketRow{At: time.UnixMilli(bts).UTC().Format(time.RFC3339)}
				buckets[bts] = br
			}
			br.Requests++
			br.TotalTokens += totT
			switch bCat {
			case "aistudio":
				br.AITokens += totT
			case "antigravity":
				br.AGYTokens += totT
			case "gpt":
				br.GPTTokens += totT
			default:
				br.FallbackTokens += totT
			}

			if model != "" {
				mk := bCat + ":" + model
				mr, ok := models[mk]
				if !ok {
					mr = &modelRow{Backend: bCat, Model: model}
					models[mk] = mr
				}
				mr.Requests++
				mr.TotalTokens += totT
				mr.CostUSD += cost
				if ttft > 0 && status >= 200 && status < 300 {
					mr.ttftSum += ttft
					mr.ttftCnt++
				}
			}

			if kid == "" {
				kid = "direct"
				kname = "未标记"
			}
			kr, ok := keys[kid]
			if !ok {
				kr = &keyRow{KeyID: kid, KeyName: kname}
				keys[kid] = kr
			}
			kr.Requests++
			if status >= 200 && status < 300 {
				kr.Succeeded++
			} else if status == 429 {
				kr.RateLimited++
				kr.Failed++
			} else {
				kr.Failed++
			}
			kr.TotalTokens += totT
			kr.CostUSD += cost
		}
	}

	sort.Slice(ttfts, func(i, j int) bool { return ttfts[i] < ttfts[j] })
	sort.Slice(durs, func(i, j int) bool { return durs[i] < durs[j] })

	bKeys := make([]int64, 0, len(buckets))
	for k := range buckets {
		bKeys = append(bKeys, k)
	}
	sort.Slice(bKeys, func(i, j int) bool { return bKeys[i] < bKeys[j] })
	bList := make([]*bucketRow, 0, len(bKeys))
	for _, k := range bKeys {
		bList = append(bList, buckets[k])
	}

	mList := make([]*modelRow, 0, len(models))
	for _, m := range models {
		if m.ttftCnt > 0 {
			m.AvgTTFTMs = m.ttftSum / m.ttftCnt
		}
		mList = append(mList, m)
	}
	sort.Slice(mList, func(i, j int) bool {
		if mList[i].TotalTokens != mList[j].TotalTokens {
			return mList[i].TotalTokens > mList[j].TotalTokens
		}
		return mList[i].Requests > mList[j].Requests
	})

	kList := make([]*keyRow, 0, len(keys))
	for _, k := range keys {
		kList = append(kList, k)
	}
	sort.Slice(kList, func(i, j int) bool {
		if kList[i].TotalTokens != kList[j].TotalTokens {
			return kList[i].TotalTokens > kList[j].TotalTokens
		}
		return kList[i].Requests > kList[j].Requests
	})

	return map[string]any{
		"bucket_seconds": bucketSec,
		"totals":         overall,
		"by_backend":     byBackend,
		"buckets":        bList,
		"by_model":       mList,
		"by_key":         kList,
		"errors":         errorCodes,
		"latency": map[string]any{
			"ttft_p50_ms":  percentileInt64(ttfts, 0.50),
			"ttft_p95_ms":  percentileInt64(ttfts, 0.95),
			"dur_p50_ms":   percentileInt64(durs, 0.50),
			"dur_p95_ms":   percentileInt64(durs, 0.95),
			"sample_count": len(ttfts),
		},
	}
}

func (s *poolStore) queryLogs(limit int, errorsOnly bool) []RequestRecord {
	if limit <= 0 || limit > 200 {
		limit = 40
	}
	q := `SELECT ts,key_id,key_name,backend,model,path,status,ttft_ms,duration_ms,input_tokens,reasoning_tokens,output_tokens,total_tokens,cost_usd,failover,error_snippet FROM request_logs`
	if errorsOnly {
		q += ` WHERE status < 200 OR status >= 300`
	}
	q += ` ORDER BY ts DESC LIMIT ?`
	rows, err := s.db.Query(q, limit)
	if err != nil {
		return []RequestRecord{}
	}
	defer rows.Close()
	out := make([]RequestRecord, 0, limit)
	for rows.Next() {
		var r RequestRecord
		var fo int
		if rows.Scan(&r.TS, &r.KeyID, &r.KeyName, &r.Backend, &r.Model, &r.Path, &r.Status, &r.TTFTMs, &r.DurationMs, &r.InputTokens, &r.ReasoningTokens, &r.OutputTokens, &r.TotalTokens, &r.CostUSD, &fo, &r.ErrorSnippet) == nil {
			r.Failover = fo != 0
			out = append(out, r)
		}
	}
	return out
}

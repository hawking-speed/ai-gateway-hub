package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	quotaPollInterval   = 15 * time.Minute
	updateCheckInterval = 30 * time.Minute
)

type resetEvent struct {
	At      string `json:"at"`
	Account string `json:"account"`
	Kind    string `json:"kind"` // "early_reset", "reset"
	Bucket  string `json:"bucket"`
	Detail  string `json:"detail"`
}

type officialNotice struct {
	Kind   string   `json:"kind"` // "danger", "update", "official", "version"
	Title  string   `json:"title"`
	Detail string   `json:"detail"`
	URL    string   `json:"url,omitempty"`
	Models []string `json:"models,omitempty"`
}

type updateInfo struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	URL       string `json:"url"`
}

type bucketSnap struct {
	Remaining float64 `json:"remaining"`
	ResetTime string  `json:"reset_time"`
}

type persistedWatchState struct {
	Snapshots map[string]map[string]bucketSnap `json:"snapshots"`
	Events    []resetEvent                     `json:"events"`
}

type warmupState struct {
	mu           sync.RWMutex
	dataFile     string
	lastCheck    time.Time
	lastUpdCheck time.Time
	agyUpdate    *updateInfo
	aiUpdate     *updateInfo
	gptUpdate    *updateInfo
	snapshots    map[string]map[string]bucketSnap
	events       []resetEvent
}

func (ws *warmupState) init(dataDir string) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	ws.dataFile = filepath.Join(dataDir, "quota_watch.json")
	ws.snapshots = make(map[string]map[string]bucketSnap)
	if raw, err := os.ReadFile(ws.dataFile); err == nil {
		var st persistedWatchState
		if json.Unmarshal(raw, &st) == nil {
			if st.Snapshots != nil {
				ws.snapshots = st.Snapshots
			}
			// Keep only genuine reset events (drop old automated warmup spam)
			for _, ev := range st.Events {
				if ev.Kind != "warmup" {
					ws.events = append(ws.events, ev)
				}
			}
		}
	}
}

func (ws *warmupState) saveLocked() {
	if ws.dataFile == "" {
		return
	}
	raw, err := json.MarshalIndent(persistedWatchState{
		Snapshots: ws.snapshots,
		Events:    ws.events,
	}, "", "  ")
	if err == nil {
		_ = os.WriteFile(ws.dataFile, raw, 0600)
	}
}

func (ws *warmupState) addEventLocked(ev resetEvent) {
	evTime, _ := time.Parse(time.RFC3339, ev.At)
	for _, old := range ws.events {
		if old.Account == ev.Account && old.Bucket == ev.Bucket && old.Kind == ev.Kind {
			if ot, err := time.Parse(time.RFC3339, old.At); err == nil && evTime.Sub(ot) < 20*time.Minute {
				return
			}
		}
	}
	ws.events = append([]resetEvent{ev}, ws.events...)
	if len(ws.events) > 24 {
		ws.events = ws.events[:24]
	}
}

func (ws *warmupState) observeAccounts(accs []agyAccountItem) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if ws.snapshots == nil {
		ws.snapshots = make(map[string]map[string]bucketSnap)
	}
	now := time.Now()
	ws.lastCheck = now
	changed := false

	for _, acc := range accs {
		if acc.State == "disabled" || acc.State == "error" {
			continue
		}
		if acc.TokenExpiry != "" {
			if exp, err := time.Parse(time.RFC3339Nano, acc.TokenExpiry); err == nil && now.Sub(exp) > 15*time.Minute {
				continue
			}
		}
		prevMap := ws.snapshots[acc.ID]
		if prevMap == nil {
			prevMap = make(map[string]bucketSnap)
			ws.snapshots[acc.ID] = prevMap
		}
		for _, q := range acc.Quota {
			if q.BucketID != "gemini-5h" && q.BucketID != "gemini-weekly" && q.BucketID != "3p-5h" && q.BucketID != "3p-weekly" {
				continue
			}
			prev, hasPrev := prevMap[q.BucketID]
			if hasPrev {
				jump := q.RemainingFraction - prev.Remaining
				if jump >= 0.10 || (prev.Remaining < 0.95 && q.RemainingFraction >= 0.995) {
					early := false
					if prev.ResetTime != "" {
						if prevReset, err := time.Parse(time.RFC3339, prev.ResetTime); err == nil {
							if now.Add(15 * time.Minute).Before(prevReset) {
								early = true
							}
						}
					}
					kind := "reset"
					label := bucketLabel(q.BucketID)
					detail := fmt.Sprintf("%s 额度已重置回血（%d%% → %d%%）", label, int(prev.Remaining*100+0.5), int(q.RemainingFraction*100+0.5))
					if early {
						kind = "early_reset"
						detail = fmt.Sprintf("检测到 %s 提前重置/官方回补（%d%% → %d%%）", label, int(prev.Remaining*100+0.5), int(q.RemainingFraction*100+0.5))
					}
					log.Printf("[safety-watch] %s %s: %s", acc.ID, kind, detail)
					ws.addEventLocked(resetEvent{
						At:      now.Format(time.RFC3339),
						Account: acc.ID,
						Kind:    kind,
						Bucket:  q.BucketID,
						Detail:  detail,
					})
					changed = true
				}
			}
			if !hasPrev || prev.Remaining != q.RemainingFraction || prev.ResetTime != q.ResetTime {
				prevMap[q.BucketID] = bucketSnap{
					Remaining: q.RemainingFraction,
					ResetTime: q.ResetTime,
				}
				changed = true
			}
		}
	}
	if changed {
		ws.saveLocked()
	}
}

func bucketLabel(id string) string {
	switch id {
	case "gemini-5h":
		return "Gemini 5h"
	case "gemini-weekly":
		return "Gemini 每周"
	case "3p-5h":
		return "Claude(3p) 5h"
	case "3p-weekly":
		return "Claude(3p) 每周"
	default:
		return id
	}
}

func (ws *warmupState) snapshot() map[string]any {
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	last := ""
	if !ws.lastCheck.IsZero() {
		last = ws.lastCheck.Format("15:04:05")
	}
	evs := make([]resetEvent, len(ws.events))
	copy(evs, ws.events)
	return map[string]any{
		"heartbeat_enabled": false,
		"last_check":        last,
		"agy_update":        ws.agyUpdate,
		"aistudio_update":   ws.aiUpdate,
		"gpt_update":        ws.gptUpdate,
		"events":            evs,
	}
}

func (ws *warmupState) getUpdates() (*updateInfo, *updateInfo, *updateInfo) {
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	return ws.agyUpdate, ws.aiUpdate, ws.gptUpdate
}

func versionLagMinor(cur, latest string) int {
	parse := func(v string) (int, int) {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		parts := strings.Split(v, ".")
		var maj, min int
		if len(parts) >= 1 {
			fmt.Sscanf(parts[0], "%d", &maj)
		}
		if len(parts) >= 2 {
			fmt.Sscanf(parts[1], "%d", &min)
		}
		return maj, min
	}
	cMaj, cMin := parse(cur)
	lMaj, lMin := parse(latest)
	if lMaj > cMaj {
		return 10
	}
	if lMaj == cMaj && lMin > cMin {
		return lMin - cMin
	}
	return 0
}

func extractSecurityAndNotices(
	modelsRaw []any,
	agyStatus map[string]any,
	agyUpd *updateInfo,
	aiUpd *updateInfo,
	gptUpd *updateInfo,
	agyAccts []agyAccountItem,
	aiAcctsRaw any,
	gptAccts []map[string]any,
) []officialNotice {
	var out []officialNotice

	// 1. High-priority security alerts: proxy binary updates & AGY client fingerprint drift
	if agyUpd != nil && agyUpd.Available && agyUpd.Latest != "" && agyUpd.Latest != agyUpd.Current {
		out = append(out, officialNotice{
			Kind:   "update",
			Title:  "Antigravity2API 有新版本",
			Detail: fmt.Sprintf("当前 %s → 最新 %s（建议及时升级内核同步官方指纹）", agyUpd.Current, agyUpd.Latest),
			URL:    agyUpd.URL,
		})
	}
	if aiUpd != nil && aiUpd.Available && aiUpd.Latest != "" && aiUpd.Latest != aiUpd.Current {
		out = append(out, officialNotice{
			Kind:   "update",
			Title:  "AIStudio2API 有新版本",
			Detail: fmt.Sprintf("当前 %s → 最新 %s（建议保持内核最新）", aiUpd.Current, aiUpd.Latest),
			URL:    aiUpd.URL,
		})
	}
	if gptUpd != nil && gptUpd.Available && gptUpd.Latest != "" && gptUpd.Latest != gptUpd.Current {
		out = append(out, officialNotice{
			Kind:   "update",
			Title:  "CLIProxyAPI (GPT) 有新版本",
			Detail: fmt.Sprintf("当前 %s → 最新 %s（建议保持 GPT 反代内核最新）", gptUpd.Current, gptUpd.Latest),
			URL:    gptUpd.URL,
		})
	}
	if agyStatus != nil {
		curV, _ := agyStatus["client_version"].(string)
		latV, _ := agyStatus["latest_version"].(string)
		lag := versionLagMinor(curV, latV)
		if curV != "" && latV != "" && curV != latV {
			if lag >= 2 {
				out = append(out, officialNotice{
					Kind:   "danger",
					Title:  "AGY 客户端指纹落后警报",
					Detail: fmt.Sprintf("当前反代模拟客户端 %s，官方已升至 %s（落后 %d 个小版本），存在 TOS 风控风险，建议轻量使用并关注内核更新", curV, latV, lag),
				})
			} else {
				out = append(out, officialNotice{
					Kind:   "version",
					Title:  "Antigravity 官方客户端更新",
					Detail: fmt.Sprintf("官方客户端已更新至 %s（当前模拟 %s）", latV, curV),
				})
			}
		}
	}

	// 2. Account risk alerts (AGY disabled/error + AI Studio restricted/auth_required)
	now := time.Now()
	for _, a := range agyAccts {
		if a.State == "disabled" {
			out = append(out, officialNotice{
				Kind:   "danger",
				Title:  "AGY 账号被禁用",
				Detail: fmt.Sprintf("%s 处于 disabled 状态（可能触发 TOS_VIOLATION），建议移出 AGY 池避免反复报错", a.ID),
			})
		} else if a.State == "error" {
			out = append(out, officialNotice{
				Kind:   "danger",
				Title:  "AGY 账号需验证",
				Detail: fmt.Sprintf("%s 触发验证限制（VALIDATION_REQUIRED），点右侧链接完成验证后恢复", a.ID),
				URL:    a.VerifyURL,
			})
		} else if a.TokenExpiry != "" {
			if exp, err := time.Parse(time.RFC3339Nano, a.TokenExpiry); err == nil && now.Sub(exp) > 15*time.Minute {
				out = append(out, officialNotice{
					Kind:   "danger",
					Title:  "AGY Token 失效",
					Detail: fmt.Sprintf("%s 的 OAuth Token 已过期未刷新，请检查账号状态", a.ID),
				})
			}
		}
	}
	if arr, ok := aiAcctsRaw.([]any); ok {
		for _, item := range arr {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			en, _ := m["enabled"].(bool)
			if !en {
				continue
			}
			id, _ := m["id"].(string)
			st, _ := m["state"].(string)
			if st == "restricted" {
				out = append(out, officialNotice{
					Kind:   "danger",
					Title:  "AI Studio 账号需验证",
					Detail: fmt.Sprintf("%s 在 AI Studio 侧受限，登录该账号打开 verify-account 点一下即可恢复", id),
					URL:    "https://aistudio.google.com/verify-account",
				})
			} else if st == "auth_required" {
				out = append(out, officialNotice{
					Kind:   "danger",
					Title:  "AI Studio Cookie 失效",
					Detail: fmt.Sprintf("%s 在 AI Studio 侧登录态失效（401），需重新抓号或禁用", id),
				})
			}
		}
	}

	// 2b. GPT / Codex account alerts & subscription expiry reminders
	for _, g := range gptAccts {
		email, _ := g["email"].(string)
		if email == "" {
			email, _ = g["account"].(string)
		}
		disabled, _ := g["disabled"].(bool)
		unavail, _ := g["unavailable"].(bool)
		st, _ := g["status"].(string)
		if disabled || unavail || (st != "" && st != "active") {
			msg, _ := g["status_message"].(string)
			detail := fmt.Sprintf("GPT 账号 %s 当前状态异常（status=%s）", email, st)
			if msg != "" {
				detail += "：" + msg
			}
			out = append(out, officialNotice{
				Kind:   "danger",
				Title:  "GPT 账号状态异常",
				Detail: detail,
			})
		}
		if subUntil, _ := g["subscription_until"].(string); subUntil != "" {
			if exp, err := time.Parse(time.RFC3339, subUntil); err == nil {
				rem := time.Until(exp)
				if rem <= 0 {
					out = append(out, officialNotice{
						Kind:   "danger",
						Title:  "ChatGPT 订阅已到期",
						Detail: fmt.Sprintf("GPT 账号 %s 订阅已于 %s 到期，请续费或切换账号", email, exp.In(time.Local).Format("01/02 15:04")),
					})
				} else if rem <= 5*24*time.Hour {
					days := int(rem.Hours()/24 + 0.5)
					if days < 1 {
						days = 1
					}
					out = append(out, officialNotice{
						Kind:   "official",
						Title:  "ChatGPT 订阅即将到期",
						Detail: fmt.Sprintf("GPT 账号 %s 的 Plus 订阅将于 %s 到期（剩余约 %d 天）", email, exp.In(time.Local).Format("01/02 15:04"), days),
					})
				}
			}
		}
	}

	// 3. Official model announcements from AGY /api/models
	byDesc := make(map[string][]string)
	keywords := []string{"leaving", "no longer", "reset", "deprecat", "starting on", "bonus", "promo", "refill", "migrating", "retiring"}
	for _, item := range modelsRaw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id, _ := m["id"].(string)
		desc, _ := m["description"].(string)
		desc = strings.TrimSpace(desc)
		if id == "" || desc == "" || strings.Contains(id, "(") {
			continue
		}
		low := strings.ToLower(desc)
		matched := false
		for _, kw := range keywords {
			if strings.Contains(low, kw) {
				matched = true
				break
			}
		}
		if matched {
			byDesc[desc] = append(byDesc[desc], id)
		}
	}
	descs := make([]string, 0, len(byDesc))
	for d := range byDesc {
		descs = append(descs, d)
	}
	sort.Strings(descs)
	for _, desc := range descs {
		ms := byDesc[desc]
		sort.Strings(ms)
		title := "官方模型公告"
		low := strings.ToLower(desc)
		if strings.Contains(low, "reset") || strings.Contains(low, "refill") || strings.Contains(low, "bonus") {
			title = "官方额度/重置公告"
		} else if strings.Contains(low, "leaving") || strings.Contains(low, "no longer") || strings.Contains(low, "deprecat") {
			title = "官方模型变更/下线公告"
		}
		out = append(out, officialNotice{
			Kind:   "official",
			Title:  title,
			Detail: desc,
			Models: ms,
		})
	}
	return out
}

// startPassiveMonitor runs ONLY read-only local quota & release checks.
// Automated upstream heartbeat/warmup requests are permanently disabled to avoid anti-abuse patterns.
func (ps *panelServer) startPassiveMonitor() {
	ps.warmup.init(ps.cfg.DataDir)
	log.Printf("[safety-watch] 被动安全与更新监测已启动（已关闭所有自动心跳/预热请求）")

	go func() {
		time.Sleep(10 * time.Second)
		ps.pollQuotasAndUpdates()
		qTicker := time.NewTicker(quotaPollInterval)
		defer qTicker.Stop()
		for range qTicker.C {
			ps.pollQuotasAndUpdates()
		}
	}()
}

type agyQuotaItem struct {
	BucketID          string  `json:"bucket_id"`
	Window            string  `json:"window"`
	RemainingFraction float64 `json:"remaining_fraction"`
	ResetTime         string  `json:"reset_time"`
}

type agyAccountItem struct {
	ID          string         `json:"id"`
	State       string         `json:"state"`
	Tier        string         `json:"tier"`
	TokenExpiry string         `json:"token_expiry"`
	VerifyURL   string         `json:"verify_url"`
	Quota       []agyQuotaItem `json:"quota"`
}

func (ps *panelServer) fetchAGYAccountsTyped(client *http.Client) ([]agyAccountItem, error) {
	resp, err := client.Get(ps.cfg.AGYURL + "/api/accounts")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var payload struct {
		Accounts []agyAccountItem `json:"accounts"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	return payload.Accounts, nil
}

func (ps *panelServer) pollQuotasAndUpdates() {
	var agyAccts []agyAccountItem
	var agyStatus map[string]any
	var agyModels []any
	if client, err := ps.agyClient(); err == nil {
		if accs, err := ps.fetchAGYAccountsTyped(client); err == nil {
			agyAccts = accs
			ps.warmup.observeAccounts(accs)
		}
		if resp, err := client.Get(ps.cfg.AGYURL + "/api/status"); err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&agyStatus)
			resp.Body.Close()
		}
		if resp, err := client.Get(ps.cfg.AGYURL + "/api/models"); err == nil {
			var d map[string]any
			if json.NewDecoder(resp.Body).Decode(&d) == nil {
				agyModels, _ = d["models"].([]any)
			}
			resp.Body.Close()
		}
	}
	ps.warmup.mu.RLock()
	needUpd := time.Since(ps.warmup.lastUpdCheck) >= updateCheckInterval
	ps.warmup.mu.RUnlock()
	if needUpd {
		ps.refreshUpdates()
	}

	// Passive notification evaluation (zero upstream AI heartbeat pings)
	var aiAcctsRaw any
	if c, err := ps.aiClient(); err == nil {
		if resp, err := c.Get(ps.cfg.AIStudioURL + "/api/accounts"); err == nil {
			var d map[string]any
			if json.NewDecoder(resp.Body).Decode(&d) == nil {
				aiAcctsRaw = d["accounts"]
			}
			resp.Body.Close()
		}
	}
	gptSummary := ps.fetchGPTSummary()
	gptAccts, _ := gptSummary["accounts"].([]map[string]any)
	agyUpd, aiUpd, gptUpd := ps.warmup.getUpdates()
	notices := extractSecurityAndNotices(agyModels, agyStatus, agyUpd, aiUpd, gptUpd, agyAccts, aiAcctsRaw, gptAccts)

	var recent429 int64
	if pm := ps.fetchPoolMetrics(time.Now().Add(-15*time.Minute), time.Now()); pm != nil {
		if tot, ok := pm["totals"].(map[string]any); ok {
			if rl, ok := tot["rate_limited"].(float64); ok {
				recent429 = int64(rl)
			}
		}
	}
	ps.evaluateAndNotify(notices, recent429)
}

func (ps *panelServer) refreshUpdates() {
	var agyU, aiU, gptU *updateInfo
	if c, err := ps.agyClient(); err == nil {
		if resp, err := c.Get(ps.cfg.AGYURL + "/api/update"); err == nil {
			var u updateInfo
			if json.NewDecoder(resp.Body).Decode(&u) == nil && u.Current != "" {
				agyU = &u
			}
			resp.Body.Close()
		}
	}
	if c, err := ps.aiClient(); err == nil {
		if resp, err := c.Get(ps.cfg.AIStudioURL + "/api/update"); err == nil {
			var u updateInfo
			if json.NewDecoder(resp.Body).Decode(&u) == nil && u.Current != "" {
				aiU = &u
			}
			resp.Body.Close()
		}
	}
	if ps.cfg.GPTURL != "" {
		c := &http.Client{Timeout: 8 * time.Second}
		if req, err := http.NewRequest("GET", ps.cfg.GPTURL+"/v0/management/latest-version", nil); err == nil {
			req.Header.Set("Authorization", "Bearer "+ps.cfg.GPTMgmtSecret)
			if resp, err := c.Do(req); err == nil {
				var lv struct {
					LatestVersion string `json:"latest-version"`
				}
				if resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&lv) == nil && lv.LatestVersion != "" {
					cur := ps.cfg.GPTVersion
					gptU = &updateInfo{
						Current:   cur,
						Latest:    lv.LatestVersion,
						Available: cur != "" && lv.LatestVersion != cur,
						URL:       "https://github.com/router-for-me/CLIProxyAPI/releases",
					}
				}
				resp.Body.Close()
			}
		}
	}
	ps.warmup.mu.Lock()
	ps.warmup.lastUpdCheck = time.Now()
	if agyU != nil {
		ps.warmup.agyUpdate = agyU
	}
	if aiU != nil {
		ps.warmup.aiUpdate = aiU
	}
	if gptU != nil {
		ps.warmup.gptUpdate = gptU
	}
	ps.warmup.mu.Unlock()
}

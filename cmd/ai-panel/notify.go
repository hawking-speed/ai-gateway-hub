package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type notifyConfig struct {
	Enabled         bool   `json:"enabled"`
	CooldownMinutes int    `json:"cooldown_minutes"`
	BarkURL         string `json:"bark_url"`         // e.g. https://api.day.app/YOUR_KEY
	TelegramToken   string `json:"telegram_token"`   // Bot token
	TelegramChatID  string `json:"telegram_chat_id"` // Chat/user ID
	FeishuWebhook   string `json:"feishu_webhook"`   // https://open.feishu.cn/open-apis/bot/v2/hook/...
	DingTalkWebhook string `json:"dingtalk_webhook"` // https://oapi.dingtalk.com/robot/send?access_token=...
}

type panelSettings struct {
	PasskeyOnly bool         `json:"passkey_only"`
	Notify      notifyConfig `json:"notify"`
}

type alertNotifier struct {
	mu       sync.Mutex
	lastSent map[string]time.Time
}

func newAlertNotifier() *alertNotifier {
	return &alertNotifier{
		lastSent: make(map[string]time.Time),
	}
}

func (ps *panelServer) settingsPath() string {
	return filepath.Join(ps.cfg.DataDir, "settings.json")
}

func (ps *panelServer) loadSettings() {
	ps.settings = panelSettings{
		PasskeyOnly: false,
		Notify: notifyConfig{
			Enabled:         false,
			CooldownMinutes: 360,
		},
	}
	if raw, err := os.ReadFile(ps.settingsPath()); err == nil {
		var s panelSettings
		if json.Unmarshal(raw, &s) == nil {
			if s.Notify.CooldownMinutes <= 0 {
				s.Notify.CooldownMinutes = 360
			}
			ps.settings = s
		}
	}
}

func (ps *panelServer) saveSettingsLocked() {
	raw, _ := json.MarshalIndent(ps.settings, "", "  ")
	_ = os.WriteFile(ps.settingsPath(), raw, 0600)
}

func (ps *panelServer) getSettings() panelSettings {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	return ps.settings
}

func (an *alertNotifier) send(cfg notifyConfig, dedupKey, title, body string, force bool) map[string]string {
	results := map[string]string{}
	if !force && !cfg.Enabled {
		return results
	}
	cooldown := time.Duration(cfg.CooldownMinutes) * time.Minute
	if cooldown <= 0 {
		cooldown = 6 * time.Hour
	}
	if !force && dedupKey != "" {
		an.mu.Lock()
		if prev, ok := an.lastSent[dedupKey]; ok && time.Since(prev) < cooldown {
			an.mu.Unlock()
			return results
		}
		an.lastSent[dedupKey] = time.Now()
		an.mu.Unlock()
	}

	client := &http.Client{Timeout: 10 * time.Second}
	postJSON := func(name, endpoint string, payload any) {
		raw, _ := json.Marshal(payload)
		resp, err := client.Post(endpoint, "application/json", bytes.NewReader(raw))
		if err != nil {
			results[name] = "error: " + err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			results[name] = fmt.Sprintf("HTTP %d OK", resp.StatusCode)
		} else {
			results[name] = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
		}
	}

	if u := strings.TrimSpace(cfg.BarkURL); u != "" {
		u = strings.TrimRight(u, "/")
		postJSON("bark", u, map[string]any{
			"title": title,
			"body":  body,
			"group": "AI-Proxy",
		})
	}
	if tok := strings.TrimSpace(cfg.TelegramToken); tok != "" && strings.TrimSpace(cfg.TelegramChatID) != "" {
		ep := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", tok)
		postJSON("telegram", ep, map[string]any{
			"chat_id": strings.TrimSpace(cfg.TelegramChatID),
			"text":    title + "\n\n" + body,
		})
	}
	if u := strings.TrimSpace(cfg.FeishuWebhook); u != "" {
		postJSON("feishu", u, map[string]any{
			"msg_type": "text",
			"content":  map[string]string{"text": title + "\n" + body},
		})
	}
	if u := strings.TrimSpace(cfg.DingTalkWebhook); u != "" {
		postJSON("dingtalk", u, map[string]any{
			"msgtype": "text",
			"text":    map[string]string{"content": "[AI反代告警] " + title + "\n" + body},
		})
	}
	if len(results) > 0 && !force {
		log.Printf("[notify] sent alert %q -> %v", title, results)
	}
	return results
}

func (ps *panelServer) evaluateAndNotify(notices []officialNotice, pool429Recent int64) {
	st := ps.getSettings()
	if !st.Notify.Enabled {
		return
	}
	for _, n := range notices {
		switch n.Kind {
		case "danger":
			key := "danger:" + n.Title + ":" + n.Detail
			ps.notifier.send(st.Notify, key, "🚨 "+n.Title, n.Detail, false)
		case "update":
			key := "update:" + n.Title + ":" + n.Detail
			ps.notifier.send(st.Notify, key, "🔄 "+n.Title, n.Detail, false)
		case "official":
			if strings.Contains(n.Title, "订阅即将到期") {
				key := "sub:" + n.Detail
				ps.notifier.send(st.Notify, key, "⏳ "+n.Title, n.Detail, false)
			}
		}
	}
	if pool429Recent >= 10 {
		ps.notifier.send(st.Notify, "spike:429", "⚠️ 限流激增告警", fmt.Sprintf("过去 15 分钟内网关出现 %d 次 429 限流，请检查号池负载或兜底上游。", pool429Recent), false)
	}
}

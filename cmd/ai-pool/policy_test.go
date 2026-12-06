package main

import (
	"net/http"
	"testing"
)

func TestMatchModelAllowed(t *testing.T) {
	cases := []struct {
		allowed, model string
		want           bool
	}{
		{"", "gpt-4", true},
		{"*", "anything", true},
		{"gemini*", "Gemini-2.5-pro", true},
		{"gemini*", "gpt-4", false},
		{"gpt-4, claude*", "claude-3", true},
		{"gpt-4", "gpt-4o", true},
		{"gpt-4", "gemini", false},
		{"gpt-4", "", true},
	}
	for _, c := range cases {
		if got := matchModelAllowed(c.allowed, c.model); got != c.want {
			t.Errorf("matchModelAllowed(%q,%q)=%v want %v", c.allowed, c.model, got, c.want)
		}
	}
}

func TestParseUsageJSON(t *testing.T) {
	u, ok := parseUsageJSON([]byte(`{"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	if !ok || u.Input != 10 || u.Output != 5 || u.Total != 15 {
		t.Fatalf("openai usage: %+v ok=%v", u, ok)
	}
	u, ok = parseUsageJSON([]byte(`{"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":4,"totalTokenCount":7}}`))
	if !ok || u.Total != 7 {
		t.Fatalf("gemini usage: %+v ok=%v", u, ok)
	}
	if _, ok := parseUsageJSON([]byte(`not json`)); ok {
		t.Fatal("invalid json should fail")
	}
	if _, ok := parseUsageJSON(nil); ok {
		t.Fatal("empty should fail")
	}
}

func TestCheckAndConsumeKey(t *testing.T) {
	s := &poolStore{keyUsage: make(map[string]*keyUsageDay)}
	if code, _ := s.checkAndConsumeKey(nil, "x"); code != 0 {
		t.Fatalf("nil key should pass, got %d", code)
	}
	vk := &VirtualKey{ID: "k1", Name: "test", AllowedModels: "gemini*", RPMLimit: 2}
	if code, _ := s.checkAndConsumeKey(vk, "gpt-4"); code != 403 {
		t.Fatalf("expected 403, got %d", code)
	}
	for i := 0; i < 2; i++ {
		if code, msg := s.checkAndConsumeKey(vk, "gemini-pro"); code != 0 {
			t.Fatalf("req %d blocked: %d %s", i, code, msg)
		}
	}
	if code, _ := s.checkAndConsumeKey(vk, "gemini-pro"); code != 429 {
		t.Fatalf("expected 429 RPM, got %d", code)
	}
	vk2 := &VirtualKey{ID: "k2", Name: "daily", DailyReqLimit: 1}
	s.checkAndConsumeKey(vk2, "m")
	if code, _ := s.checkAndConsumeKey(vk2, "m"); code != 429 {
		t.Fatalf("expected 429 daily, got %d", code)
	}
}

func TestUpstreamSecurityGuards(t *testing.T) {
	allowed := []string{"/v1/chat/completions", "/v1/models", "/v1/responses", "/v1beta/models/gemini:generateContent"}
	for _, p := range allowed {
		if !isAllowedUpstreamPath(p) {
			t.Errorf("expected path %q to be allowed", p)
		}
	}
	blocked := []string{"/api/admin", "/v0/management/usage", "/v1/../api/admin", "/v1beta/../v0/keys", "", "/"}
	for _, p := range blocked {
		if isAllowedUpstreamPath(p) {
			t.Errorf("expected path %q to be blocked", p)
		}
	}

	if got := sanitizeRawQuery("key=sk-secret&alt=sse"); got != "alt=sse" {
		t.Errorf("sanitizeRawQuery = %q, want alt=sse", got)
	}
	if got := sanitizeRawQuery("key=sk-secret"); got != "" {
		t.Errorf("sanitizeRawQuery = %q, want empty", got)
	}

	h := http.Header{}
	h.Set("Authorization", "Bearer sk-client")
	h.Set("x-api-key", "sk-client")
	h.Set("x-goog-api-key", "sk-client")
	h.Set("Cookie", "ai_panel_session=abc")
	h.Set("X-Internal-Token", "secret")
	h.Set("Content-Type", "application/json")
	stripSensitiveClientHeaders(h)
	for _, k := range []string{"Authorization", "x-api-key", "x-goog-api-key", "Cookie", "X-Internal-Token"} {
		if h.Get(k) != "" {
			t.Errorf("header %s was not stripped", k)
		}
	}
	if h.Get("Content-Type") != "application/json" {
		t.Errorf("non-sensitive header Content-Type was stripped")
	}
}

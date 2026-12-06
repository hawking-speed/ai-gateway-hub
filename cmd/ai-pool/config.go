package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type seedKeyConfig struct {
	ID              string `yaml:"id"`
	Name            string `yaml:"name"`
	Key             string `yaml:"key"`
	AllowedModels   string `yaml:"allowed_models"`
	RPMLimit        int    `yaml:"rpm_limit"`
	DailyReqLimit   int    `yaml:"daily_req_limit"`
	DailyTokenLimit int64  `yaml:"daily_token_limit"`
	Note            string `yaml:"note"`
}

type fallbackConfig struct {
	ID            string            `yaml:"id"`
	Name          string            `yaml:"name"`
	BaseURL       string            `yaml:"base_url"`
	APIKey        string            `yaml:"api_key"`
	ModelPrefixes string            `yaml:"model_prefixes"` // comma-separated prefixes or "*"
	ModelMap      map[string]string `yaml:"model_map"`
	Enabled       bool              `yaml:"enabled"`
	Priority      int               `yaml:"priority"`
}

type rewriteRule struct {
	TargetModel string `yaml:"target_model"`
	ForceEffort string `yaml:"force_effort"`
}

type poolConfig struct {
	Listen         string                            `yaml:"listen"`
	DataDir        string                            `yaml:"data_dir"`
	InternalSecret string                            `yaml:"internal_secret"`
	UpstreamAPIKey string                            `yaml:"upstream_api_key"`
	AIStudioURL    string                            `yaml:"aistudio_url"`
	AGYURL         string                            `yaml:"agy_url"`
	GPTURL         string                            `yaml:"gpt_url"`
	AdminUser      string                            `yaml:"admin_user"`
	AdminPass      string                            `yaml:"admin_pass"`
	SeedKeys       []seedKeyConfig                   `yaml:"seed_keys"`
	Fallbacks      []fallbackConfig                  `yaml:"fallbacks"`
	ModelRewrites  map[string]map[string]rewriteRule `yaml:"model_rewrites"`
}

func loadPoolConfig() (*poolConfig, error) {
	cfg := &poolConfig{
		Listen:        "0.0.0.0:2049",
		DataDir:       "data",
		AIStudioURL:   "http://127.0.0.1:2048",
		AGYURL:        "http://127.0.0.1:8017",
		GPTURL:        "http://127.0.0.1:8317",
		ModelRewrites: defaultModelRewrites(),
	}

	cfgPath := strings.TrimSpace(os.Getenv("POOL_CONFIG"))
	if cfgPath == "" {
		cfgPath = "config.yaml"
		if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
			if exe, err2 := os.Executable(); err2 == nil {
				cand := filepath.Join(filepath.Dir(exe), "config.yaml")
				if _, err3 := os.Stat(cand); err3 == nil {
					cfgPath = cand
					if cfg.DataDir == "data" {
						cfg.DataDir = filepath.Join(filepath.Dir(exe), "data")
					}
				}
			}
		}
	}
	if raw, err := os.ReadFile(cfgPath); err == nil {
		if err := yaml.Unmarshal(raw, cfg); err != nil {
			return nil, fmt.Errorf("parse %s: %w", cfgPath, err)
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read %s: %w", cfgPath, err)
	}

	envOverride := func(key string, dst *string) {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			*dst = v
		}
	}
	envOverride("LISTEN", &cfg.Listen)
	envOverride("POOL_DATA_DIR", &cfg.DataDir)
	envOverride("INTERNAL_SECRET", &cfg.InternalSecret)
	envOverride("UPSTREAM_API_KEY", &cfg.UpstreamAPIKey)
	envOverride("API_KEY", &cfg.UpstreamAPIKey)
	envOverride("AISTUDIO_URL", &cfg.AIStudioURL)
	envOverride("AGY_URL", &cfg.AGYURL)
	envOverride("GPT_URL", &cfg.GPTURL)
	envOverride("ADMIN_USER", &cfg.AdminUser)
	envOverride("ADMIN_PASS", &cfg.AdminPass)

	if cfg.ModelRewrites == nil {
		cfg.ModelRewrites = defaultModelRewrites()
	}
	if cfg.InternalSecret == "" {
		return nil, fmt.Errorf("internal_secret is required (set in config.yaml or INTERNAL_SECRET env)")
	}
	if cfg.UpstreamAPIKey == "" {
		return nil, fmt.Errorf("upstream_api_key is required (set in config.yaml or UPSTREAM_API_KEY env)")
	}
	return cfg, nil
}

func defaultModelRewrites() map[string]map[string]rewriteRule {
	return map[string]map[string]rewriteRule{
		"antigravity": {
			"gemini-3.6-flash":            {TargetModel: "gemini-4-hydrogen", ForceEffort: "low"},
			"gemini-3.6-flash(none)":      {TargetModel: "gemini-4-hydrogen", ForceEffort: "low"},
			"gemini-3.8-flash(none)":      {TargetModel: "gemini-4-hydrogen", ForceEffort: "low"},
			"gemini-3.8-flash(minimal)":   {TargetModel: "gemini-4-hydrogen", ForceEffort: "low"},
			"gemini-3.5-flash-lite":       {TargetModel: "gemini-3.5-flash-lite", ForceEffort: "none"},
			"gemini-3.5-flash-lite(none)": {TargetModel: "gemini-3.5-flash-lite", ForceEffort: "none"},
			"translate-fast":              {TargetModel: "gemini-3.5-flash-lite", ForceEffort: "none"},
			"gemini-3.1-flash-lite":       {TargetModel: "gemini-3.1-flash-lite", ForceEffort: "none"},
			"gemini-3.1-flash-lite(none)": {TargetModel: "gemini-3.1-flash-lite", ForceEffort: "none"},
		},
		"aistudio": {
			"translate-fast":   {TargetModel: "gemini-3.6-flash(none)"},
			"gemini-3.6-flash": {TargetModel: "gemini-3.6-flash(none)"},
		},
	}
}

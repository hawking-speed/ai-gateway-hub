package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type publicURLsConfig struct {
	Pool     string `yaml:"pool" json:"pool"`
	AIStudio string `yaml:"aistudio" json:"aistudio"`
	AGY      string `yaml:"agy" json:"agy"`
	GPT      string `yaml:"gpt" json:"gpt"`
}

type config struct {
	ListenAddr     string           `yaml:"listen"`
	RPID           string           `yaml:"rp_id"`
	RPOrigins      []string         `yaml:"rp_origins"`
	DataDir        string           `yaml:"data_dir"`
	TZ             string           `yaml:"tz"`
	AdminUser      string           `yaml:"admin_user"`
	AdminPass      string           `yaml:"admin_pass"`
	InternalSecret string           `yaml:"internal_secret"`
	ProxyAPIKey    string           `yaml:"proxy_api_key"`
	AIStudioURL    string           `yaml:"aistudio_url"`
	AGYURL         string           `yaml:"agy_url"`
	GPTURL         string           `yaml:"gpt_url"`
	GPTMgmtSecret  string           `yaml:"gpt_mgmt_secret"`
	GPTVersion     string           `yaml:"gpt_current_version"`
	PoolURL        string           `yaml:"pool_url"`
	PublicURLs     publicURLsConfig `yaml:"public_urls"`
}

func loadConfig() (config, error) {
	cfg := config{
		ListenAddr:  "0.0.0.0:2080",
		DataDir:     "data",
		TZ:          "UTC",
		AdminUser:   "admin",
		AIStudioURL: "http://127.0.0.1:2048",
		AGYURL:      "http://127.0.0.1:8017",
		GPTURL:      "http://127.0.0.1:8317",
		GPTVersion:  "v8.1.17",
		PoolURL:     "http://127.0.0.1:2049",
	}

	cfgPath := strings.TrimSpace(os.Getenv("PANEL_CONFIG"))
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
		if err := yaml.Unmarshal(raw, &cfg); err != nil {
			return cfg, fmt.Errorf("parse %s: %w", cfgPath, err)
		}
	} else if !os.IsNotExist(err) {
		return cfg, fmt.Errorf("read %s: %w", cfgPath, err)
	}

	env := func(k string, dst *string) {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			*dst = v
		}
	}
	env("PANEL_LISTEN", &cfg.ListenAddr)
	env("PANEL_RP_ID", &cfg.RPID)
	env("PANEL_DATA_DIR", &cfg.DataDir)
	env("PANEL_TZ", &cfg.TZ)
	env("PANEL_ADMIN_USER", &cfg.AdminUser)
	env("PANEL_ADMIN_PASS", &cfg.AdminPass)
	env("INTERNAL_SECRET", &cfg.InternalSecret)
	env("PANEL_PROXY_API_KEY", &cfg.ProxyAPIKey)
	env("AISTUDIO_LOCAL_URL", &cfg.AIStudioURL)
	env("AGY_LOCAL_URL", &cfg.AGYURL)
	env("GPT_LOCAL_URL", &cfg.GPTURL)
	env("GPT_MGMT_SECRET", &cfg.GPTMgmtSecret)
	env("GPT_CURRENT_VERSION", &cfg.GPTVersion)
	env("POOL_LOCAL_URL", &cfg.PoolURL)

	if originsRaw := strings.TrimSpace(os.Getenv("PANEL_RP_ORIGINS")); originsRaw != "" {
		var origins []string
		for _, o := range strings.Split(originsRaw, ",") {
			o = strings.TrimSpace(o)
			if o != "" {
				origins = append(origins, o)
			}
		}
		if len(origins) > 0 {
			cfg.RPOrigins = origins
		}
	}

	if cfg.RPID == "" {
		cfg.RPID = "localhost"
	}
	if len(cfg.RPOrigins) == 0 {
		cfg.RPOrigins = []string{"https://" + cfg.RPID}
	}
	if cfg.InternalSecret == "" {
		return cfg, fmt.Errorf("internal_secret is required (set in config.yaml or INTERNAL_SECRET env)")
	}
	if cfg.AdminPass == "" {
		return cfg, fmt.Errorf("admin_pass is required (set in config.yaml or PANEL_ADMIN_PASS env)")
	}
	if cfg.GPTMgmtSecret == "" {
		cfg.GPTMgmtSecret = cfg.AdminPass
	}
	return cfg, nil
}

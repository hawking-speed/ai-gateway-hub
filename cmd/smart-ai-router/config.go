package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type routeConfig struct {
	Name       string `yaml:"name"`
	ListenAddr string `yaml:"listen_addr"`
	LANTarget  string `yaml:"lan_target"`
	WANTarget  string `yaml:"wan_target"`
	ProbePath  string `yaml:"probe_path"`
	ProbeToken string `yaml:"probe_token"`
}

type panelTargetConfig struct {
	LANTarget  string `yaml:"lan_target"`
	WANTarget  string `yaml:"wan_target"`
	ProbePath  string `yaml:"probe_path"`
	ProbeToken string `yaml:"probe_token"`
}

type routerConfig struct {
	InternalSecret string            `yaml:"internal_secret"`
	Panel          panelTargetConfig `yaml:"panel"`
	Routes         []routeConfig     `yaml:"routes"`
}

func loadRouterConfig() (*routerConfig, error) {
	cfgPath := strings.TrimSpace(os.Getenv("ROUTER_CONFIG"))
	if cfgPath == "" {
		// Look next to binary first (great for Windows/LaunchAgent), then current dir, then ~/.config/smart-ai-router/config.yaml
		var candidates []string
		if exe, err := os.Executable(); err == nil {
			candidates = append(candidates, filepath.Join(filepath.Dir(exe), "config.yaml"))
		}
		candidates = append(candidates, "config.yaml")
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates, filepath.Join(home, ".config", "smart-ai-router", "config.yaml"))
		}
		for _, c := range candidates {
			if _, err := os.Stat(c); err == nil {
				cfgPath = c
				break
			}
		}
	}
	if cfgPath == "" {
		return nil, fmt.Errorf("config.yaml not found (set ROUTER_CONFIG or place config.yaml next to binary or in ~/.config/smart-ai-router/)")
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", cfgPath, err)
	}
	var cfg routerConfig
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", cfgPath, err)
	}
	if v := strings.TrimSpace(os.Getenv("INTERNAL_SECRET")); v != "" {
		cfg.InternalSecret = v
	}
	if len(cfg.Routes) == 0 {
		return nil, fmt.Errorf("no routes configured in %s", cfgPath)
	}
	return &cfg, nil
}

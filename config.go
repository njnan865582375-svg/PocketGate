package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Provider 是一个服务商（OpenAI 兼容上游）。
type Provider struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`     // openai | anthropic
	BaseURL string   `json:"base_url"` // 不含 /v1
	APIKey  string   `json:"api_key"`
	Enabled *bool    `json:"enabled,omitempty"` // 缺省视为启用
	Models  []string `json:"models,omitempty"`
}

func (p *Provider) on() bool { return p.Enabled == nil || *p.Enabled }

// Config 是全部配置。
type Config struct {
	Addr        string            `json:"addr"`
	LocalToken  string            `json:"local_token"`
	AllowNoKey  bool              `json:"allow_no_key"`
	Providers   []Provider        `json:"providers"`
	Default     string            `json:"default"`
	Aliases     map[string]string `json:"aliases"`
	LegacyUps   []Provider        `json:"upstreams,omitempty"` // 兼容老配置
}

func homeDir() string {
	if h := os.Getenv("POCKETGATE_HOME"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	return filepath.Join(home, ".pocketgate")
}

func configPath(explicit string) string {
	if explicit != "" {
		return explicit
	}
	return filepath.Join(homeDir(), "config.json")
}

func defaultConfig() *Config {
	return &Config{
		Addr:       "127.0.0.1:8787",
		LocalToken: "pg-local-change-me",
		AllowNoKey: true,
		Providers:  []Provider{},
		Default:    "",
		Aliases:    map[string]string{},
	}
}

// LoadConfig 读取配置；不存在时写一份空模板并返回。
func LoadConfig(explicit string) (*Config, string, error) {
	p := configPath(explicit)
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		cfg := defaultConfig()
		if e := os.MkdirAll(filepath.Dir(p), 0o755); e != nil {
			return nil, p, e
		}
		out, _ := json.MarshalIndent(cfg, "", "  ")
		if e := os.WriteFile(p, out, 0o600); e != nil {
			return nil, p, e
		}
		return cfg, p, nil
	}
	if err != nil {
		return nil, p, err
	}
	cfg := &Config{}
	if err := json.Unmarshal(b, cfg); err != nil {
		return nil, p, err
	}
	// 老配置里的 upstreams 自动升级成 providers
	if len(cfg.Providers) == 0 && len(cfg.LegacyUps) > 0 {
		cfg.Providers = cfg.LegacyUps
	}
	if cfg.Addr == "" {
		cfg.Addr = "127.0.0.1:8787"
	}
	if cfg.Aliases == nil {
		cfg.Aliases = map[string]string{}
	}
	return cfg, p, nil
}

func (c *Config) find(name string) *Provider {
	for i := range c.Providers {
		if c.Providers[i].Name == name {
			return &c.Providers[i]
		}
	}
	return nil
}

// defaultProvider 依次尝试：配置里的 default、第一个启用的。
func (c *Config) defaultProvider() *Provider {
	if c.Default != "" {
		if p := c.find(c.Default); p != nil && p.on() {
			return p
		}
	}
	for i := range c.Providers {
		if c.Providers[i].on() {
			return &c.Providers[i]
		}
	}
	return nil
}

// resolve 把客户端传来的模型名解析成 (服务商, 真实模型名)。
// 支持：别名、provider/model、models 列表里的裸模型名、最后兜底到默认服务商。
func (c *Config) resolve(model string) (*Provider, string) {
	if target, ok := c.Aliases[model]; ok {
		if p, real, ok := c.splitTarget(target); ok {
			return p, real
		}
	}
	if p, real, ok := c.splitTarget(model); ok {
		return p, real
	}
	for i := range c.Providers {
		if !c.Providers[i].on() {
			continue
		}
		for _, m := range c.Providers[i].Models {
			if m == model {
				return &c.Providers[i], model
			}
		}
	}
	if p := c.defaultProvider(); p != nil {
		return p, model
	}
	return nil, model
}

func (c *Config) splitTarget(s string) (*Provider, string, bool) {
	for i := range c.Providers {
		if !c.Providers[i].on() {
			continue
		}
		name := c.Providers[i].Name
		if len(s) > len(name)+1 && s[:len(name)] == name && s[len(name)] == '/' {
			return &c.Providers[i], s[len(name)+1:], true
		}
	}
	return nil, "", false
}

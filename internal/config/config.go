// Package config loads the gateway's provider priority list and tuning
// parameters from a JSON file. API keys are deliberately not part of this
// file, they're read from environment variables at startup instead, so a
// config file can be committed to the repo without ever risking a secret
// ending up in it.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type ProviderConfig struct {
	// Type is one of "mock", "anthropic", "openai".
	Type string `json:"type"`
	Name string `json:"name"`

	// BaseURL is only used by mock providers, pointing at a
	// cmd/mockprovider instance.
	BaseURL string `json:"base_url,omitempty"`

	// Model is used by the real anthropic/openai adapters as the default
	// model when a request doesn't specify one.
	Model string `json:"model,omitempty"`
}

type Config struct {
	CacheTTLMS int              `json:"cache_ttl_ms"`
	CooldownMS int              `json:"cooldown_ms"`
	Providers  []ProviderConfig `json:"providers"`
}

func (c *Config) CacheTTL() time.Duration {
	return time.Duration(c.CacheTTLMS) * time.Millisecond
}

func (c *Config) Cooldown() time.Duration {
	return time.Duration(c.CooldownMS) * time.Millisecond
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config %s: %w", path, err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config %s: %w", path, err)
	}
	if len(cfg.Providers) == 0 {
		return nil, fmt.Errorf("config %s configures no providers", path)
	}
	return &cfg, nil
}

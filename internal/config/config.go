package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Endpoint  string   `yaml:"endpoint"`
	APIKey    string   `yaml:"api_key,omitempty"`
	APIKeyEnv string   `yaml:"api_key_env,omitempty"`
	Models    []Model  `yaml:"models"`
	Defaults  Defaults `yaml:"defaults"`
}

type Model struct {
	Name        string         `yaml:"name"`
	ID          string         `yaml:"id"`
	Description string         `yaml:"description,omitempty"`
	Endpoint    string         `yaml:"endpoint,omitempty"`
	APIKey      string         `yaml:"api_key,omitempty"`
	APIKeyEnv   string         `yaml:"api_key_env,omitempty"`
	Temperature *float64       `yaml:"temperature,omitempty"`
	MaxTokens   int            `yaml:"max_tokens,omitempty"`
	// Reasoning is passed through to the API as the `reasoning` field,
	// e.g. `{ effort: high }` for OpenRouter reasoning models.
	Reasoning any `yaml:"reasoning,omitempty"`
	// Extra is merged into the request body verbatim — for any
	// provider-specific passthroughs (top_p, frequency_penalty, etc.).
	Extra map[string]any `yaml:"extra,omitempty"`
}

type Defaults struct {
	Concurrency    int     `yaml:"concurrency"`
	RunsPerTest    int     `yaml:"runs_per_test"`
	TimeoutSeconds int     `yaml:"timeout_seconds"`
	Temperature    float64 `yaml:"temperature"`
	OutputDir      string  `yaml:"output_dir"`
}

func Load(path string) (*Config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", abs, err)
	}
	var c Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", abs, err)
	}
	c.applyDefaults()
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) applyDefaults() {
	if c.Defaults.Concurrency <= 0 {
		c.Defaults.Concurrency = 8
	}
	if c.Defaults.RunsPerTest <= 0 {
		c.Defaults.RunsPerTest = 1
	}
	if c.Defaults.TimeoutSeconds <= 0 {
		c.Defaults.TimeoutSeconds = 120
	}
	if c.Defaults.Temperature == 0 {
		c.Defaults.Temperature = 1.0
	}
	if c.Defaults.OutputDir == "" {
		c.Defaults.OutputDir = "./results"
	}
}

func (c *Config) validate() error {
	if c.Endpoint == "" {
		return errors.New("config: endpoint is required")
	}
	if len(c.Models) == 0 {
		return errors.New("config: at least one model must be configured")
	}
	seen := map[string]bool{}
	for i, m := range c.Models {
		if m.Name == "" {
			return fmt.Errorf("config: models[%d] missing name", i)
		}
		if m.ID == "" {
			return fmt.Errorf("config: models[%d] (%s) missing id", i, m.Name)
		}
		if seen[m.Name] {
			return fmt.Errorf("config: duplicate model name %q", m.Name)
		}
		seen[m.Name] = true
	}
	return nil
}

// ResolveAPIKey returns the API key for a model, falling back to global config
// and finally to the OPENAI_API_KEY environment variable.
func (c *Config) ResolveAPIKey(m Model) string {
	if m.APIKey != "" {
		return m.APIKey
	}
	if m.APIKeyEnv != "" {
		if v := os.Getenv(m.APIKeyEnv); v != "" {
			return v
		}
	}
	if c.APIKey != "" {
		return c.APIKey
	}
	if c.APIKeyEnv != "" {
		if v := os.Getenv(c.APIKeyEnv); v != "" {
			return v
		}
	}
	return os.Getenv("OPENAI_API_KEY")
}

// ResolveEndpoint returns the endpoint for a model, falling back to global.
func (c *Config) ResolveEndpoint(m Model) string {
	if m.Endpoint != "" {
		return m.Endpoint
	}
	return c.Endpoint
}

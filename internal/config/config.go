package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	
	"gopkg.in/yaml.v3"
)

type ProviderConfig struct {
	APIKey  string `yaml:"api_key"`
	BaseURL string `yaml:"base_url"`
}
type ModelConfig struct {
	Name     string `yaml:"name"`
	Provider string `yaml:"provider"`
	Default  bool   `yaml:"default"`
}
type RequestConfig struct {
	TimeoutSeconds  int `yaml:"timeout_seconds"`
	MaxOutputTokens int `yaml:"max_output_tokens"`
}
type Config struct {
	DefaultModel string                    `yaml:"default_model"`
	Providers    map[string]ProviderConfig `yaml:"providers"`
	Models       []ModelConfig             `yaml:"models"`
	Request      RequestConfig             `yaml:"request"`
}

func (c *Config) Timeout() time.Duration {
	if c.Request.TimeoutSeconds <= 0 {
		return 120 * time.Second
	}
	return time.Duration(c.Request.TimeoutSeconds) * time.Second
}
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}
	var c Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config file: %w", err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}
func (c *Config) Validate() error {
	if c.DefaultModel == "" {
		return errors.New("config: default model is required")
	}
	if len(c.Models) == 0 {
		return errors.New("config: at least one model is required")
	}
	name := make(map[string]struct{}, len(c.Models))
	for _, m := range c.Models {
		if m.Name == "" {
			return errors.New("config: model name is required")
		}
		if m.Provider == "" {
			return errors.New("config: model provider is required")
		}
		if _, ok := c.Providers[m.Provider]; !ok {
			return fmt.Errorf("config: provider %s is required", m.Provider)
		}
		name[m.Name] = struct{}{}
	}
	if _, ok := name[c.DefaultModel]; !ok {
		return fmt.Errorf("config: default model %s is required", c.DefaultModel)
	}
	return nil
}
func (c *Config) ProviderAPIKey(name string) (string, error) {
	envName := apiKeyEnvVar(name)
	if key := os.Getenv(envName); key != "" {
		return key, nil
	}
	if pc, ok := c.Providers[name]; ok && pc.APIKey != "" {
		return pc.APIKey, nil
	}
	return "", fmt.Errorf("config: missing API key for provider %q (set %s or providers.%s.api_key)", name, envName, name)
}

func apiKeyEnvVar(name string) string {
	switch name {
	case "gemini":
		return "GEMINI_API_KEY"
	case "openai":
		return "OPENAI_API_KEY"
	case "anthropic":
		return "ANTHROPIC_API_KEY"
	default:
		return "KRAKEN_" + strings.ToUpper(name) + "_API_KEY"
	}
}

package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	// 未配置超时时的兜底值，防止请求无限挂起（§20 超时处理）。
	defaultTimeoutSeconds = 120
	// 未配置最大输出 token 时的兜底值。
	// 若为 0，max_tokens 会因 omitempty 被整个省略，API 将使用自身默认上限，
	// 导致输出长度与成本不可控（§2.4 Token Efficiency）。
	defaultMaxTokens = 1024
)

// ProviderConfig 描述单个 Provider 的连接配置。
// APIKey 建议留空，改由环境变量提供，避免密钥落盘（§17）。
type ProviderConfig struct {
	APIKey  string `yaml:"api_key"`
	BaseURL string `yaml:"base_url"`
}

// ModelConfig 是配置文件中一条模型声明。
// 默认模型只由顶层 default_model 决定，此处刻意不设 default 字段，
// 避免两套机制并存导致配置与实际行为不一致。
// Model Registry 把「别名 / API Model ID / 能力」三者分离：
//   - Name         用户在 CLI 使用的别名，例如 gemini-flash
//   - Model        实际发给厂商 API 的模型标识，例如 gemini-2.5-flash；留空回退到 Name
//   - Capabilities 精确模型能力引用的键；留空回退到 Model
type ModelConfig struct {
	Name         string `yaml:"name"`
	Model        string `yaml:"model"`
	Capabilities string `yaml:"capabilities"`
	Provider     string `yaml:"provider"`
}

// RequestConfig 是全局请求参数，对所有模型生效。
type RequestConfig struct {
	TimeoutSeconds  int `yaml:"timeout_seconds"`
	MaxOutputTokens int `yaml:"max_output_tokens"`
}

// Config 是 config.yaml 的根结构。
type Config struct {
	DefaultModel string                    `yaml:"default_model"`
	Providers    map[string]ProviderConfig `yaml:"providers"`
	Models       []ModelConfig             `yaml:"models"`
	Request      RequestConfig             `yaml:"request"`
}

// Timeout 返回请求超时。未配置或配置为非正数时回落到默认值，
// 保证上层拿到的永远是一个可用的正数时长。
func (c *Config) Timeout() time.Duration {
	if c.Request.TimeoutSeconds <= 0 {
		return defaultTimeoutSeconds * time.Second
	}
	return time.Duration(c.Request.TimeoutSeconds) * time.Second
}

// MaxTokens 返回单次请求的最大输出 token 数。
// 同样做兜底，确保 max_tokens 字段一定会被发出去，而不是被省略。
func (c *Config) MaxTokens() int {
	if c.Request.MaxOutputTokens <= 0 {
		return defaultMaxTokens
	}
	return c.Request.MaxOutputTokens
}

// LoadConfig 读取并解析配置文件，解析后立即校验。
// 任何一步失败都返回错误而非半成品配置，避免程序带着错误配置继续运行（§20）。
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

// Validate 在启动阶段一次性暴露所有配置结构错误，
// 而不是等到第一次请求才失败（§20 invalid configuration）。
func (c *Config) Validate() error {
	if c.DefaultModel == "" {
		return errors.New("config: default model is required")
	}
	if len(c.Models) == 0 {
		return errors.New("config: at least one model is required")
	}
	// 收集模型名，用于「默认模型存在性」和「重名」两项校验。
	name := make(map[string]struct{}, len(c.Models))
	for _, m := range c.Models {
		if m.Name == "" {
			return errors.New("config: model name is required")
		}
		if m.Provider == "" {
			return errors.New("config: model provider is required")
		}
		// 模型引用了未声明的 provider，多属拼写错误，必须拦截。
		if _, ok := c.Providers[m.Provider]; !ok {
			return fmt.Errorf("config: provider %s is required", m.Provider)
		}
		// 重名会导致后一个配置静默失效（按名字查找只命中第一个），必须拦截。
		if _, ok := name[m.Name]; ok {
			return fmt.Errorf("config: model named %s is already registered", m.Name)
		}
		name[m.Name] = struct{}{}
	}
	// default_model 指向不存在的模型时，启动即报错，而不是等到请求时才失败。
	if _, ok := name[c.DefaultModel]; !ok {
		return fmt.Errorf("config: default model %s is required", c.DefaultModel)
	}
	return nil
}

// ProviderAPIKey 按「环境变量优先、配置文件兜底」的顺序取密钥。
// 环境变量优先是为了让用户不必把密钥写进文件（§17）。
func (c *Config) ProviderAPIKey(name string) (string, error) {
	envName := apiKeyEnvVar(name)
	if key := os.Getenv(envName); key != "" {
		return key, nil
	}
	if pc, ok := c.Providers[name]; ok && pc.APIKey != "" {
		return pc.APIKey, nil
	}
	// 错误信息里带上应设置的环境变量名，减少用户排查成本。
	return "", fmt.Errorf("config: missing API key for provider %q (set %s or providers.%s.api_key)", name, envName, name)
}

// apiKeyEnvVar 把 provider 名映射到约定的环境变量名。
// 已知 provider 用各自的官方命名习惯；未知 provider 走通用前缀，方便扩展。
func apiKeyEnvVar(name string) string {
	switch name {
	case "gemini":
		return "GEMINI_API_KEY"
	case "openai":
		return "OPENAI_API_KEY"
	case "ark":
		return "ARK_API_KEY"
	case "anthropic":
		return "ANTHROPIC_API_KEY"
	default:
		return "KRAKEN_" + strings.ToUpper(name) + "_API_KEY"
	}
}

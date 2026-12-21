package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeConfig 在临时目录写一份配置文件并返回路径。
// 用 t.TempDir() 保证用例之间互不干扰、自动清理，也不会碰到用户真实配置（§21）。
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}
	return path
}

// validConfig 是一份可用的最小配置，供多个用例复用。
const validConfig = `
default_model: gpt-4o
providers:
  openai:
    base_url: https://api.openai.com/v1
models:
  - name: gpt-4o
    provider: openai
`

// TestLoadConfigSuccess 验证合法配置能被完整解析，各字段落到结构体上。
func TestLoadConfigSuccess(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, validConfig))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if c.DefaultModel != "gpt-4o" {
		t.Fatalf("expected default_model gpt-4o, got %q", c.DefaultModel)
	}
	if len(c.Models) != 1 || c.Models[0].Name != "gpt-4o" {
		t.Fatalf("unexpected models: %+v", c.Models)
	}
	if _, ok := c.Providers["openai"]; !ok {
		t.Fatalf("provider openai not parsed: %+v", c.Providers)
	}
}

// TestLoadConfigMissingFile 验证文件不存在时返回错误而非 panic。
func TestLoadConfigMissingFile(t *testing.T) {
	_, err := LoadConfig(filepath.Join(t.TempDir(), "not-exist.yaml"))
	if err == nil {
		t.Fatal("expected error for missing config file")
	}
}

// TestLoadConfigInvalidYAML 验证 YAML 语法错误被转换为可读错误，
// 而不是带着半截配置继续启动（§20 invalid configuration）。
func TestLoadConfigInvalidYAML(t *testing.T) {
	_, err := LoadConfig(writeConfig(t, "default_model: [unclosed"))
	if err == nil {
		t.Fatal("expected error for invalid yaml")
	}
}

// TestValidateRequiresDefaultModel 验证 default_model 为空时被拒绝。
func TestValidateRequiresDefaultModel(t *testing.T) {
	c := &Config{
		Models:    []ModelConfig{{Name: "gpt-4o", Provider: "openai"}},
		Providers: map[string]ProviderConfig{"openai": {}},
	}
	if err := c.Validate(); err == nil {
		t.Fatal("expected error when default_model is empty")
	}
}

// TestValidateRequiresAtLeastOneModel 验证没有任何模型时被拒绝。
func TestValidateRequiresAtLeastOneModel(t *testing.T) {
	c := &Config{
		DefaultModel: "gpt-4o",
		Providers:    map[string]ProviderConfig{"openai": {}},
	}
	if err := c.Validate(); err == nil {
		t.Fatal("expected error when models is empty")
	}
}

// TestValidateRequiresModelName 验证模型缺 name 时被拒绝。
func TestValidateRequiresModelName(t *testing.T) {
	c := &Config{
		DefaultModel: "gpt-4o",
		Providers:    map[string]ProviderConfig{"openai": {}},
		Models:       []ModelConfig{{Provider: "openai"}},
	}
	if err := c.Validate(); err == nil {
		t.Fatal("expected error when model name is empty")
	}
}

// TestValidateRequiresModelProvider 验证模型缺 provider 时被拒绝。
func TestValidateRequiresModelProvider(t *testing.T) {
	c := &Config{
		DefaultModel: "gpt-4o",
		Providers:    map[string]ProviderConfig{"openai": {}},
		Models:       []ModelConfig{{Name: "gpt-4o"}},
	}
	if err := c.Validate(); err == nil {
		t.Fatal("expected error when model provider is empty")
	}
}

// TestValidateUnknownProvider 验证模型引用了未声明的 provider 时被拒绝。
// 这类错误几乎都是拼写问题，必须在启动阶段暴露。
func TestValidateUnknownProvider(t *testing.T) {
	c := &Config{
		DefaultModel: "gpt-4o",
		Providers:    map[string]ProviderConfig{"openai": {}},
		Models:       []ModelConfig{{Name: "gpt-4o", Provider: "openai-typo"}},
	}
	if err := c.Validate(); err == nil {
		t.Fatal("expected error for undefined provider")
	}
}

// TestValidateDefaultModelNotConfigured 验证 default_model 指向不存在的模型时被拒绝，
// 否则问题会被推迟到第一次请求才暴露，排查成本更高。
func TestValidateDefaultModelNotConfigured(t *testing.T) {
	c := &Config{
		DefaultModel: "gpt-5-turbo",
		Providers:    map[string]ProviderConfig{"openai": {}},
		Models:       []ModelConfig{{Name: "gpt-4o", Provider: "openai"}},
	}
	if err := c.Validate(); err == nil {
		t.Fatal("expected error for default_model not in models")
	}
}

// TestValidateDuplicateModelName 验证重名模型被拒绝。
// 重名会让后一条配置静默失效（按名字查找只命中第一个），属于隐蔽错误。
func TestValidateDuplicateModelName(t *testing.T) {
	c := &Config{
		DefaultModel: "gpt-4o",
		Providers:    map[string]ProviderConfig{"openai": {}, "ark": {}},
		Models: []ModelConfig{
			{Name: "gpt-4o", Provider: "openai"},
			{Name: "gpt-4o", Provider: "ark"},
		},
	}
	if err := c.Validate(); err == nil {
		t.Fatal("expected error for duplicate model name")
	}
}

// TestProviderAPIKeyFromEnv 验证环境变量优先于配置文件里的明文 key，
// 保证「只用环境变量」这一更安全的用法确实生效（§17）。
func TestProviderAPIKeyFromEnv(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-from-env")

	c := &Config{
		Providers: map[string]ProviderConfig{
			"openai": {APIKey: "sk-from-file"},
		},
	}
	key, err := c.ProviderAPIKey("openai")
	if err != nil {
		t.Fatalf("provider api key: %v", err)
	}
	if key != "sk-from-env" {
		t.Fatalf("expected env key to win, got %q", key)
	}
}

// TestProviderAPIKeyFromFile 验证环境变量为空时回落到配置文件里的 key。
func TestProviderAPIKeyFromFile(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")

	c := &Config{
		Providers: map[string]ProviderConfig{
			"openai": {APIKey: "sk-from-file"},
		},
	}
	key, err := c.ProviderAPIKey("openai")
	if err != nil {
		t.Fatalf("provider api key: %v", err)
	}
	if key != "sk-from-file" {
		t.Fatalf("expected file key, got %q", key)
	}
}

// TestProviderAPIKeyMissing 验证两处都取不到 key 时报错，
// 且错误信息提示应设置的环境变量名（§20 missing api key）。
func TestProviderAPIKeyMissing(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")

	c := &Config{Providers: map[string]ProviderConfig{"openai": {}}}
	_, err := c.ProviderAPIKey("openai")
	if err == nil {
		t.Fatal("expected error when api key is missing")
	}
	if !strings.Contains(err.Error(), "OPENAI_API_KEY") {
		t.Fatalf("error should mention env var name, got: %v", err)
	}
}

// TestTimeoutDefault 验证未配置或配置为非正数时回落到 120s，
// 保证请求永远不会无限挂起（§20 超时处理）。
func TestTimeoutDefault(t *testing.T) {
	c := &Config{}
	if got := c.Timeout(); got != 120*time.Second {
		t.Fatalf("expected 120s default, got %v", got)
	}

	c = &Config{Request: RequestConfig{TimeoutSeconds: -5}}
	if got := c.Timeout(); got != 120*time.Second {
		t.Fatalf("expected 120s for negative value, got %v", got)
	}
}

// TestTimeoutFromConfig 验证配置了正数时按秒生效。
func TestTimeoutFromConfig(t *testing.T) {
	c := &Config{Request: RequestConfig{TimeoutSeconds: 30}}
	if got := c.Timeout(); got != 30*time.Second {
		t.Fatalf("expected 30s, got %v", got)
	}
}

// TestMaxTokensDefault 验证未配置或配置为非正数时回落到 1024。
// 这个兜底很关键：否则 max_tokens 会因 omitempty 被省略，
// API 将使用自身默认上限，输出与成本都不可控（§2.4）。
func TestMaxTokensDefault(t *testing.T) {
	c := &Config{}
	if got := c.MaxTokens(); got != 1024 {
		t.Fatalf("expected 1024 default max tokens, got %d", got)
	}

	c = &Config{Request: RequestConfig{MaxOutputTokens: -1}}
	if got := c.MaxTokens(); got != 1024 {
		t.Fatalf("expected 1024 for negative value, got %d", got)
	}
}

// TestMaxTokensFromConfig 验证配置了正数时按配置生效。
func TestMaxTokensFromConfig(t *testing.T) {
	c := &Config{Request: RequestConfig{MaxOutputTokens: 4096}}
	if got := c.MaxTokens(); got != 4096 {
		t.Fatalf("expected 4096, got %d", got)
	}
}

// TestAPIKeyEnvVarMapping 验证各 provider 对应的环境变量名映射，
// 特别是后来接入的 ark（火山方舟）走 ARK_API_KEY，
// 以及未知 provider 的通用前缀规则。
func TestAPIKeyEnvVarMapping(t *testing.T) {
	cases := map[string]string{
		"openai":    "OPENAI_API_KEY",
		"ark":       "ARK_API_KEY",
		"gemini":    "GEMINI_API_KEY",
		"anthropic": "ANTHROPIC_API_KEY",
		"custom":    "KRAKEN_CUSTOM_API_KEY",
	}
	for providerName, want := range cases {
		if got := apiKeyEnvVar(providerName); got != want {
			t.Errorf("apiKeyEnvVar(%q) = %q, want %q", providerName, got, want)
		}
	}
}

// TestLoadConfigModelRegistry 验证 V0.4 新增的 model 与 capabilities 字段能被 YAML 解析，
// 用于别名与 API Model ID 的分离。
func TestLoadConfigModelRegistry(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, `
default_model: gemini-flash
providers:
  gemini:
    base_url: https://example.com
models:
  - name: gemini-flash
    provider: gemini
    model: gemini-2.5-flash
    capabilities: gemini-2.5-flash
`))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	m := c.Models[0]
	if m.Model != "gemini-2.5-flash" {
		t.Errorf("model = %q, want gemini-2.5-flash", m.Model)
	}
	if m.Capabilities != "gemini-2.5-flash" {
		t.Errorf("capabilities = %q, want gemini-2.5-flash", m.Capabilities)
	}
}

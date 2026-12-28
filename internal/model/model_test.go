package model

import (
	"testing"

	"github.com/shenghongio/kraken-llm/internal/config"
)

// TestResolve 验证按名称查找命中与未命中的两种情况
func TestResolve(t *testing.T) {
	models := []Model{{Name: "a"}, {Name: "b"}}
	resolve, err := Resolve("b", models)
	if err != nil || resolve.Name != "b" {
		t.Fatalf("resolve b: %v", err)
	}
	if _, err := Resolve("z", models); err == nil {
		t.Fatal("expected error for missing model")
	}
}

// TestFromConfig 验证配置到运行期模型的字段映射，
// 并确认运行期模型不携带任何默认标记（默认模型只由配置顶层决定）。
func TestFromConfig(t *testing.T) {
	out := FromConfig([]config.ModelConfig{
		{Name: "gpt-4o", Provider: "openai"},
		{Name: "ark-doubao", Provider: "ark"},
	})
	if len(out) != 2 {
		t.Fatalf("expected 2 models, got %d", len(out))
	}
	if out[0].Name != "gpt-4o" || out[0].Provider != "openai" {
		t.Fatalf("unexpected conversion: %+v", out[0])
	}
	if out[1].Name != "ark-doubao" || out[1].Provider != "ark" {
		t.Fatalf("unexpected conversion: %+v", out[1])
	}
}

// TestFromConfigEmpty 验证空配置得到空列表而非 nil，
// 让上层可以安全地遍历而不必判空。
func TestFromConfigEmpty(t *testing.T) {
	out := FromConfig(nil)
	if out == nil {
		t.Fatal("expected non-nil empty slice")
	}
	if len(out) != 0 {
		t.Fatalf("expected empty slice, got %d", len(out))
	}
}

// TestFromConfigModelID 验证别名与 API Model ID 的分离：
// 显式指定 model 时 ModelID 取 model，未指定时回退到 name（旧配置兼容）。
func TestFromConfigModelID(t *testing.T) {
	out := FromConfig([]config.ModelConfig{
		{Name: "gemini-flash", Provider: "gemini", Model: "gemini-2.5-flash"},
		{Name: "gpt-4o", Provider: "openai"}, // 旧配置：无 model 字段
	})
	if len(out) != 2 {
		t.Fatalf("expected 2 models, got %d", len(out))
	}
	if out[0].ModelID != "gemini-2.5-flash" {
		t.Errorf("ModelID = %q, want gemini-2.5-flash", out[0].ModelID)
	}
	if out[1].ModelID != "gpt-4o" {
		t.Errorf("ModelID = %q, want fallback to name gpt-4o", out[1].ModelID)
	}
}

// TestFromConfigCapabilitiesFallback 验证能力引用回退：
// 显式 capabilities 取它，否则回退到 ModelID。
func TestFromConfigCapabilitiesFallback(t *testing.T) {
	out := FromConfig([]config.ModelConfig{
		{Name: "a", Provider: "openai", Model: "gpt-x", Capabilities: "gpt-x-cap"},
		{Name: "b", Provider: "openai", Model: "gpt-y"},
	})
	if out[0].Capabilities != "gpt-x-cap" {
		t.Errorf("Capabilities = %q, want gpt-x-cap", out[0].Capabilities)
	}
	if out[1].Capabilities != "gpt-y" {
		t.Errorf("Capabilities = %q, want fallback to ModelID gpt-y", out[1].Capabilities)
	}
}

// TestCapabilitiesSupported 验证三态查询：登记返回对应值，未登记返回 unknown。
func TestCapabilitiesSupported(t *testing.T) {
	c := &Capabilities{Params: map[string]ParamSpec{
		"temperature": {State: CapSupported},
		"stream":      {State: CapUnsupported},
	}}
	if got := c.Supported("temperature"); got != CapSupported {
		t.Errorf("temperature = %q, want supported", got)
	}
	if got := c.Supported("stream"); got != CapUnsupported {
		t.Errorf("stream = %q, want unsupported", got)
	}
	if got := c.Supported("max_tokens"); got != CapUnknown {
		t.Errorf("max_tokens = %q, want unknown", got)
	}
}

// TestCapabilitiesNil 验证 nil 能力视为全部 unknown，不 panic。
func TestCapabilitiesNil(t *testing.T) {
	var c *Capabilities
	if got := c.Supported("temperature"); got != CapUnknown {
		t.Errorf("nil capabilities = %q, want unknown", got)
	}
}

// TestLookup 验证注册表按精确 Model ID 查表，未命中返回 nil。
func TestLookup(t *testing.T) {
	if Lookup("not-registered") != nil {
		t.Error("expected nil for unregistered model")
	}
}

func TestCapabilitiesValidate(t *testing.T) {
	c := &Capabilities{Params: map[string]ParamSpec{
		"reasoning_effort": ParamSpec{State: CapSupported, Values: []string{"low", "medium", "high"}},
		"thinking":         ParamSpec{State: CapUnsupported},
	}}
	if err := c.Validate("reasoning_effort", "high"); err != nil {
		t.Errorf("high should be allowed: %v", err)
	}
	if err := c.Validate("reasoning_effort", "max"); err == nil {
		t.Error("max should be rejected")
	}
	if err := c.Validate("thinking", "auto"); err == nil {
		t.Error("unsupported should be rejected")
	}
	if err := c.Validate("unknown_param", "x"); err != nil {
		t.Errorf("unknown should pass: %v", err)
	}
}

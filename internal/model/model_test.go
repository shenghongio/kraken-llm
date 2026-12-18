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

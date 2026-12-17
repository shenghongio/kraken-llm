package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runApp 用内存 buffer 跑一次 CLI，返回退出码与全部输出。
// 全程不启动子进程、不访问网络，符合 §21 测试要求。
func runApp(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	app := &App{Stdout: &out, Stderr: &out}
	code := app.Run(args)
	return code, out.String()
}

// writeConfig 写一份临时配置，返回路径。
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

const testConfig = `
default_model: gpt-4o
providers:
  openai:
    base_url: http://127.0.0.1:1/v1
  ark:
    base_url: http://127.0.0.1:1/api/v3
models:
  - name: gpt-4o
    provider: openai
  - name: ark-doubao
    provider: ark
`

// TestRunNoArgs 验证无参数时打印用法并以用法错误码退出。
func TestRunNoArgs(t *testing.T) {
	code, out := runApp(t)
	if code != exitUsage {
		t.Fatalf("expected usage exit code, got %d", code)
	}
	if !strings.Contains(out, "Usage:") {
		t.Fatalf("expected usage text, got %q", out)
	}
}

// TestRunUnknownCommand 验证未知命令被拒绝且提示用法。
func TestRunUnknownCommand(t *testing.T) {
	code, out := runApp(t, "chat")
	if code != exitUsage {
		t.Fatalf("expected usage exit code, got %d", code)
	}
	if !strings.Contains(out, "unknown command") {
		t.Fatalf("expected unknown command hint, got %q", out)
	}
}

// TestRunHelp 验证 help 以成功码退出。
func TestRunHelp(t *testing.T) {
	code, _ := runApp(t, "help")
	if code != exitOK {
		t.Fatalf("expected ok exit code, got %d", code)
	}
}

// TestAskRequiresPrompt 验证缺少提示词时报用法错误。
func TestAskRequiresPrompt(t *testing.T) {
	code, out := runApp(t, "ask", "--config", writeConfig(t, testConfig))
	if code != exitUsage {
		t.Fatalf("expected usage exit code, got %d", code)
	}
	if !strings.Contains(out, "prompt is required") {
		t.Fatalf("expected prompt hint, got %q", out)
	}
}

// TestAskMissingConfig 验证配置文件不存在时报用法错误而非崩溃。
func TestAskMissingConfig(t *testing.T) {
	code, _ := runApp(t, "ask", "--config", filepath.Join(t.TempDir(), "nope.yaml"), "hi")
	if code != exitUsage {
		t.Fatalf("expected usage exit code, got %d", code)
	}
}

// TestAskUnknownModel 验证指定未配置的模型时明确报错，
// 而不是悄悄回退到默认模型（否则用户以为换了模型却没换）。
func TestAskUnknownModel(t *testing.T) {
	code, out := runApp(t, "ask", "--config", writeConfig(t, testConfig), "-m", "not-exist", "hi")
	if code != exitUsage {
		t.Fatalf("expected usage exit code, got %d", code)
	}
	if !strings.Contains(out, "not found") {
		t.Fatalf("expected not found hint, got %q", out)
	}
}

// TestAskMissingAPIKey 验证缺少密钥时在发请求前报错，且提示所需环境变量。
func TestAskMissingAPIKey(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	code, out := runApp(t, "ask", "--config", writeConfig(t, testConfig), "hi")
	if code != exitUsage {
		t.Fatalf("expected usage exit code, got %d", code)
	}
	if !strings.Contains(out, "OPENAI_API_KEY") {
		t.Fatalf("expected env var hint, got %q", out)
	}
}

// TestModelsListsConfig 验证 models 命令忠实列出配置中的模型，并标出默认模型。
func TestModelsListsConfig(t *testing.T) {
	code, out := runApp(t, "models", "--config", writeConfig(t, testConfig))
	if code != exitOK {
		t.Fatalf("expected ok exit code, got %d", code)
	}
	if !strings.Contains(out, "gpt-4o") || !strings.Contains(out, "ark-doubao") {
		t.Fatalf("expected both models, got %q", out)
	}
	if !strings.Contains(out, "* ") {
		t.Fatalf("expected default marker, got %q", out)
	}
}

// TestAskNetworkFailure 验证上游不可达时返回运行失败码（1）而非用法码（2），
// 让脚本能区分「参数错了」与「网络抖了可以重试」（§20）。
func TestAskNetworkFailure(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	code, out := runApp(t, "ask", "--config", writeConfig(t, testConfig), "hi")
	if code != exitRuntime {
		t.Fatalf("expected runtime exit code, got %d", code)
	}
	if strings.Contains(out, "sk-test") {
		t.Fatal("error output must not leak api key")
	}
}

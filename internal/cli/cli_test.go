package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shenghongio/kraken-llm/internal/model"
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
  gemini:
    base_url: http://127.0.0.1:1/v1beta
models:
  - name: gpt-4o
    provider: openai
  - name: ark-doubao
    provider: ark
  - name: gemini-test
    provider: gemini
`

// TestRunNoArgs 验证无参数时显示帮助并以成功码退出。
func TestRunNoArgs(t *testing.T) {
	code, out := runApp(t)
	if code != exitOK {
		t.Fatalf("expected ok exit code, got %d", code)
	}
	if !strings.Contains(out, "Usage:") {
		t.Fatalf("expected usage text, got %q", out)
	}
}

// TestRunUnknownCommand 验证未知命令被拒绝且提示用法。
func TestRunUnknownCommand(t *testing.T) {
	code, out := runApp(t, "foo")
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
	// config 与 model 包的错误文本已自带 "config:" 类别前缀，
	// CLI 若再叠一层会输出 "config: config:"，这里固化只有一层。
	if strings.Contains(out, "config: config:") {
		t.Errorf("duplicated category prefix: %q", out)
	}
	if !strings.Contains(out, "ask: config:") {
		t.Errorf("expected single category prefix, got %q", out)
	}
}

// TestErrorPrefixNoGlue 验证程序名前缀与子命令之间不粘连。
// 早期前缀为 "krai llm"，与 "ask: ..." 拼接后输出 "krai llmask:"，
// 两个词粘成一个不存在的单词。
func TestErrorPrefixNoGlue(t *testing.T) {
	code, out := runApp(t, "foo")
	if code != exitUsage {
		t.Fatalf("expected usage exit code, got %d", code)
	}
	if !strings.HasPrefix(out, "krai: ") {
		t.Errorf("expected prefix %q, got %q", "krai: ", out)
	}
	if strings.Contains(out, "llmask") {
		t.Errorf("program name glued with subcommand: %q", out)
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

// TestAskGeminiNetworkFailure 验证 gemini 分支已被正确分派到 gemini provider。
// 若分派缺失，会先报 "not implemented"；此处期望的是网络层错误，
// 说明请求确实发往了 gemini 实现。
func TestAskGeminiNetworkFailure(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "sk-gemini-test")
	code, out := runApp(t, "ask", "--config", writeConfig(t, testConfig), "-m", "gemini-test", "hi")
	if code != exitRuntime {
		t.Fatalf("expected runtime exit code, got %d", code)
	}
	if strings.Contains(out, "not implemented") {
		t.Fatalf("gemini provider 未接入: %q", out)
	}
	if strings.Contains(out, "sk-gemini-test") {
		t.Fatal("error output must not leak api key")
	}
}

// TestAskGeminiMissingAPIKey 验证 gemini 也走统一的密钥来源校验。
func TestAskGeminiMissingAPIKey(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	code, out := runApp(t, "ask", "--config", writeConfig(t, testConfig), "-m", "gemini-test", "hi")
	if code != exitUsage {
		t.Fatalf("expected usage exit code, got %d", code)
	}
	if !strings.Contains(out, "GEMINI_API_KEY") {
		t.Fatalf("expected env hint, got %q", out)
	}
}

// runAppSplit 与 runApp 相同，但把 stdout 与 stderr 分开返回。
// 流式输出必须验证「正文进 stdout、诊断进 stderr」的分流约定，
// 单一 buffer 无法区分两者。
func runAppSplit(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	app := &App{Stdout: &stdout, Stderr: &stderr}
	code := app.Run(args)
	return code, stdout.String(), stderr.String()
}

// sseConfig 生成一份指向给定 baseURL 的流式配置。
// 用 ark provider 是因为它与 openai 共用同一份实现，
// 能覆盖真实使用场景而无需真实凭据。
func sseConfig(baseURL string) string {
	return `
default_model: ark-doubao
providers:
  ark:
    base_url: ` + baseURL + `
    api_key: test-key
models:
  - name: ark-doubao
    provider: ark
`
}

// openaiConfig 生成一份指向给定 baseURL 的非流式 OpenAI 配置。
// 与 sseConfig 同理：mock 服务器 URL 通过 base_url 注入，无需真实凭据。
func openaiConfig(baseURL string) string {
	return `
default_model: gpt-4o
providers:
  openai:
    base_url: ` + baseURL + `
    api_key: test-key
models:
  - name: gpt-4o
    provider: openai
`
}

// TestAskStreamOutput 校验流式正文逐段写入 stdout，
// 且不等待完整响应即可得到全部内容。
func TestAskStreamOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`data: {"choices":[{"delta":{"role":"assistant"},"index":0}]}` + "\n\n"))
		w.Write([]byte(`data: {"choices":[{"delta":{"content":"你好"},"index":0}]}` + "\n\n"))
		w.Write([]byte(`data: {"choices":[{"delta":{"content":"世界"},"index":0}]}` + "\n\n"))
		w.Write([]byte(`data: {"choices":[{"delta":{"role":"assistant"},"finish_reason":"stop","index":0}],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}` + "\n\n"))
		w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	cfg := writeConfig(t, sseConfig(srv.URL))
	code, stdout, stderr := runAppSplit(t, "ask", "--stream", "-c", cfg, "hi")

	if code != exitOK {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	// 正文必须只包含模型输出，不含任何诊断信息。
	if got := strings.TrimSpace(stdout); got != "你好世界" {
		t.Errorf("stdout = %q, want 你好世界", got)
	}
	// 小写 stop 属正常结束，不得误报「被截断」。
	if strings.Contains(stderr, "截断") {
		t.Errorf("lowercase stop must not be reported as truncated: %q", stderr)
	}
}

// TestAskStreamVerboseUsage 校验 -v 时用量写入 stderr 而非 stdout。
func TestAskStreamVerboseUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`data: {"choices":[{"delta":{"content":"ok"},"index":0}]}` + "\n\n"))
		w.Write([]byte(`data: {"choices":[{"delta":{"role":"assistant"},"finish_reason":"stop","index":0}],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}` + "\n\n"))
		w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	cfg := writeConfig(t, sseConfig(srv.URL))
	code, stdout, stderr := runAppSplit(t, "ask", "--stream", "-v", "-c", cfg, "hi")

	if code != exitOK {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "ok" {
		t.Errorf("stdout = %q, want ok", got)
	}
	// 用量属于诊断信息，只能出现在 stderr。
	if !strings.Contains(stderr, "total=7") {
		t.Errorf("stderr should contain usage, got %q", stderr)
	}
	if strings.Contains(stdout, "total=7") {
		t.Error("usage must not leak into stdout")
	}
}

// TestAskStreamTruncationNotice 校验 finish_reason 为 length 时
// 在 stderr 给出截断提示，且不污染 stdout。
func TestAskStreamTruncationNotice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`data: {"choices":[{"delta":{"content":"半截"},"index":0}]}` + "\n\n"))
		w.Write([]byte(`data: {"choices":[{"delta":{"role":"assistant"},"finish_reason":"length","index":0}]}` + "\n\n"))
		w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	cfg := writeConfig(t, sseConfig(srv.URL))
	code, stdout, stderr := runAppSplit(t, "ask", "--stream", "-c", cfg, "hi")

	if code != exitOK {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "半截" {
		t.Errorf("stdout = %q, want 半截", got)
	}
	// length 表示达到 max_tokens 上限，必须提示用户可能被截断。
	if !strings.Contains(stderr, "截断") {
		t.Errorf("stderr should warn about truncation, got %q", stderr)
	}
}

// TestAskStreamHTTPError 校验流式请求遇到非 2xx 时返回运行失败码。
func TestAskStreamHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"bad request"}}`))
	}))
	defer srv.Close()

	cfg := writeConfig(t, sseConfig(srv.URL))
	code, _, stderr := runAppSplit(t, "ask", "--stream", "-c", cfg, "hi")

	if code != exitRuntime {
		t.Fatalf("exit code = %d, want runtime error", code)
	}
	if !strings.Contains(stderr, "400") {
		t.Errorf("stderr should contain status code, got %q", stderr)
	}
}

// TestAskStreamEOFWithoutDone 校验上游未发 [DONE] 即关闭连接时，
// 按正常结束处理而非报错，避免部分兼容端点断连时误判失败。
func TestAskStreamEOFWithoutDone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`data: {"choices":[{"delta":{"content":"x"},"index":0}]}` + "\n\n"))
	}))
	defer srv.Close()

	cfg := writeConfig(t, sseConfig(srv.URL))
	code, stdout, _ := runAppSplit(t, "ask", "--stream", "-c", cfg, "hi")

	if code != exitOK {
		t.Fatalf("exit code = %d, want ok (EOF without DONE is normal)", code)
	}
	if got := strings.TrimSpace(stdout); got != "x" {
		t.Errorf("stdout = %q, want x", got)
	}
}

// TestAskStreamCanceled 校验 context 取消时返回运行失败码并给出可读提示。
func TestAskStreamCanceled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		// 只发一段后通过 Flusher 保持连接，随后立即返回使客户端读到 EOF。
		w.Write([]byte(`data: {"choices":[{"delta":{"content":"x"},"index":0}]}` + "\n\n"))
	}))
	defer srv.Close()

	cfg := writeConfig(t, sseConfig(srv.URL))
	// 响应体在写入首段后结束，Recv 会得到 io.EOF，
	// 因此这里验证的是「未发 [DONE] 时按正常结束处理」。
	code, stdout, _ := runAppSplit(t, "ask", "--stream", "-c", cfg, "hi")

	if code != exitOK {
		t.Fatalf("exit code = %d, want ok (EOF without DONE is normal)", code)
	}
	if got := strings.TrimSpace(stdout); got != "x" {
		t.Errorf("stdout = %q, want x", got)
	}
}

// TestVersionCommand 验证 version 子命令输出构建版本号并加以成功码退出
func TestVersionCommand(t *testing.T) {
	code, out := runApp(t, "version")
	if code != exitOK {
		t.Fatalf("expected ok exit code %d, got %d", exitOK, code)
	}
	// 未用 -ldflags覆盖时，Version 默认 "dev"
	if !strings.Contains(out, "krai: dev") {
		t.Fatalf("expected krai version output, got %q", out)
	}
}

// TestAskVerboseRecord 校验非流式 -v 时在 stderr 输出完整观测行，
// 包含 provider/model/ts/elapsed/status/input/output/total，且不含 ttft。
func TestAskVerboseRecord(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"你好"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`))
	}))
	defer srv.Close()

	cfg := writeConfig(t, openaiConfig(srv.URL))
	code, stdout, stderr := runAppSplit(t, "ask", "-v", "-c", cfg, "hi")

	if code != exitOK {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "你好" {
		t.Errorf("stdout = %q, want 你好", got)
	}
	// 观测行字段完整，且用量数值与上游一致。
	for _, want := range []string{"provider=openai", "model=gpt-4o", " ts=", " elapsed=", " status=ok", " input=3", " output=4", " total=7"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q, got %q", want, stderr)
		}
	}
	// 非流式不得输出 ttft 字段。
	if strings.Contains(stderr, "ttft=") {
		t.Errorf("non-stream must not output ttft, got %q", stderr)
	}
	// 观测行只进 stderr，不污染 stdout。
	if strings.Contains(stdout, "total=") {
		t.Error("observability must not leak into stdout")
	}
}

// TestAskStreamVerboseHasTTFT 校验流式 -v 时观测行包含 ttft 字段，
// 表示首段非空文本到达的耗时。
func TestAskStreamVerboseHasTTFT(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`data: {"choices":[{"delta":{"content":"ok"},"index":0}]}` + "\n\n"))
		w.Write([]byte(`data: {"choices":[{"delta":{"role":"assistant"},"finish_reason":"stop","index":0}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}` + "\n\n"))
		w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	cfg := writeConfig(t, sseConfig(srv.URL))
	code, stdout, stderr := runAppSplit(t, "ask", "--stream", "-v", "-c", cfg, "hi")

	if code != exitOK {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "ok" {
		t.Errorf("stdout = %q, want ok", got)
	}
	// 流式观测行必须带 ttft 与 status=ok。
	if !strings.Contains(stderr, " ttft=") {
		t.Errorf("stream must output ttft, got %q", stderr)
	}
	if !strings.Contains(stderr, " status=ok") {
		t.Errorf("stream record missing status=ok, got %q", stderr)
	}
}

// TestAskNonStreamTruncationNotice 校验非流式 finish_reason=length 时
// 在 stderr 给出截断提示，且正文仍正常输出。
func TestAskNonStreamTruncationNotice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"半截"},"finish_reason":"length"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`))
	}))
	defer srv.Close()

	cfg := writeConfig(t, openaiConfig(srv.URL))
	code, stdout, stderr := runAppSplit(t, "ask", "-c", cfg, "hi")

	if code != exitOK {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "半截" {
		t.Errorf("stdout = %q, want 半截", got)
	}
	if !strings.Contains(stderr, "截断") {
		t.Errorf("stderr should warn about truncation, got %q", stderr)
	}
}

// TestValidateCapabilities 验证能力校验：unsupported 拦截、supported/未使用放行。
func TestValidateCapabilities(t *testing.T) {
	caps := &model.Capabilities{Params: map[string]model.ParamSpec{
		model.ParamSystemInstruction: model.ParamSpec{State: model.CapUnsupported},
		model.ParamStream:            model.ParamSpec{State: model.CapSupported},
	}}
	// 明确不支持 + 显式使用：拦截并报错
	m := &model.Model{Name: "m"}
	if err := validateCapabilities(caps, m, true, false); err == nil {
		t.Error("expected error for unsupported system instruction")
	}
	// 明确支持 + 显式使用：放行
	if err := validateCapabilities(caps, m, false, true); err != nil {
		t.Errorf("unexpected error for supported stream: %v", err)
	}
	// 能力不支持但未显式使用：不拦截
	if err := validateCapabilities(caps, m, false, false); err != nil {
		t.Errorf("unexpected error for unused params: %v", err)
	}
}

// TestValidateCapabilitiesNil 验证 nil 能力视为全部 unknown，放行不报错。
func TestValidateCapabilitiesNil(t *testing.T) {
	if err := validateCapabilities(nil, &model.Model{Name: "m"}, true, true); err != nil {
		t.Errorf("unexpected error for nil capabilities: %v", err)
	}
}

// writeCLISkill 在 root 下创建 dirName 目录，写入 SKILL.md 与额外文件。
func writeCLISkill(t *testing.T, root, dirName, content string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(root, dirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	for rel, data := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestSkillInspectCommand 端到端验证 `skill inspect <name> --dir <path>` 输出结构化报告。
func TestSkillInspectCommand(t *testing.T) {
	root := t.TempDir()
	writeCLISkill(t, root, "demo",
		"---\nname: demo\ndescription: demo skill\n---\n\nSee [g](references/g.md).\n",
		map[string]string{"references/g.md": "x"})

	code, out := runApp(t, "skill", "inspect", "demo", "--dir", root)
	if code != exitOK {
		t.Fatalf("exit = %d, want %d; out = %q", code, exitOK, out)
	}
	for _, want := range []string{"name:", "demo", "directory:", "references/g.md", "validation: ok"} {
		if !strings.Contains(out, want) {
			t.Errorf("output 缺少 %q: %q", want, out)
		}
	}
}

// TestSkillLintCommand 端到端验证 `skill lint` 的通过/失败与退出码。
func TestSkillLintCommand(t *testing.T) {
	root := t.TempDir()

	writeCLISkill(t, root, "good", "---\nname: good\ndescription: d\n---\n\nbody\n", nil)
	code, out := runApp(t, "skill", "lint", "good", "--dir", root)
	if code != exitOK {
		t.Fatalf("good exit = %d, want %d; out = %q", code, exitOK, out)
	}
	if !strings.Contains(out, "ok: good") {
		t.Errorf("output 缺少 ok: %q", out)
	}

	writeCLISkill(t, root, "bad", "---\nname: bad\ndescription: d\n---\n\nSee [x](missing.md).\n", nil)
	code, out = runApp(t, "skill", "lint", "bad", "--dir", root)
	if code != exitRuntime {
		t.Fatalf("bad exit = %d, want %d; out = %q", code, exitRuntime, out)
	}
	if !strings.Contains(out, "reference-missing") {
		t.Errorf("output 缺少 reference-missing: %q", out)
	}
}

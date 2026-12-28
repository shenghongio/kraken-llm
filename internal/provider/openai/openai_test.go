package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shenghongio/kraken-llm/internal/provider"
)

// TestGenerateSuccess 校验一次成功调用的完整链路：
// 请求路径、鉴权头、请求体消息构造（system 置于首位）、
// 响应文本解析与 token 用量映射。
// 依据 AGENTS.md §21（request construction / response parsing）。
func TestGenerateSuccess(t *testing.T) {
	var (
		gotPath string
		gotAuth string
		gotBody chatRequest
	)

	// httptest 在本地启动假服务端，替代真实 OpenAI API，
	// 使测试不依赖真实凭据与网络（§21）。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("unmarshal request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		// 合法 OpenAI 响应的最小结构：choices + usage。
		w.Write([]byte(`{
			"choices":[{"message":{"content":"hello from model"},"finish_reason":"stop"}],
			"usage":{"prompt_tokens":11,"completion_tokens":7,"total_tokens":18}
		}`))
	}))
	defer srv.Close()

	o := New("sk-test", "gpt-4o", srv.URL, 10*time.Second)
	resp, err := o.Generate(context.Background(), &provider.Request{
		SystemInstruction: "you are terse",
		Messages: []provider.Message{
			{Role: provider.RoleUser, Content: "hi"},
			{Role: provider.RoleAssistant, Content: "hello"},
			{Role: provider.RoleUser, Content: "again"},
		},
		MaxTokens:   256,
		Temperature: 0.2,
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}

	// 路径必须是 chat/completions；写成 char/completion 会在线上 404。
	if gotPath != "/chat/completions" {
		t.Fatalf("expected path /chat/completions, got %s", gotPath)
	}

	// API key 只能走 Authorization 头，不允许拼进 URL（§17）。
	if gotAuth != "Bearer sk-test" {
		t.Fatalf("expected bearer token, got %s", gotAuth)
	}
	if !strings.HasPrefix(gotAuth, "Bearer ") {
		t.Fatal("api key must be sent via Authorization header")
	}

	// 响应文本与用量需正确回填到统一的 provider.Response。
	if resp.Text != "hello from model" {
		t.Fatalf("unexpected text: %q", resp.Text)
	}
	if resp.Usage.InputTokens != 11 || resp.Usage.OutputTokens != 7 || resp.Usage.TotalTokens != 18 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}

	// system 提示词应为第 0 条，加上 3 条对话共 4 条。
	if len(gotBody.Messages) != 4 {
		t.Fatalf("expected 4 messages (system + 3), got %d", len(gotBody.Messages))
	}
	if gotBody.Messages[0].Role != "system" || gotBody.Messages[0].Content != "you are terse" {
		t.Fatalf("system message not first: %+v", gotBody.Messages[0])
	}
	// provider.RoleAssistant 映射为 "assistant"，其余映射为 "user"（§2.3）。
	if gotBody.Messages[1].Role != "user" {
		t.Fatalf("expected user, got %s", gotBody.Messages[1].Role)
	}
	if gotBody.Messages[2].Role != "assistant" {
		t.Fatalf("expected assistant, got %s", gotBody.Messages[2].Role)
	}

	// max_tokens 会被 API 读取并限制输出长度，直接影响 token 成本（§2.4）。
	if gotBody.MaxTokens != 256 {
		t.Fatalf("expected max_tokens 256, got %d", gotBody.MaxTokens)
	}
}

// TestRequestJSONUsesMaxTokensField 直接检查原始 JSON 字段名，
// 固化「max_tokens（复数）」约定：写成 max_token 会被 API 静默忽略，
// 导致配置的最大输出 token 完全不生效。
func TestRequestJSONUsesMaxTokensField(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Errorf("unmarshal request body: %v", err)
		}
		// 单数字段名是错误写法，必须不存在。
		if _, ok := m["max_token"]; ok {
			t.Errorf("request must not use field name max_token")
		}
		// 复数字段名必须存在。
		if _, ok := m["max_tokens"]; !ok {
			t.Errorf("request must contain max_tokens")
		}
		if m["model"] != "gpt-4o" {
			t.Errorf("unexpected model field %v", m["model"])
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()

	o := New("sk-test", "gpt-4o", srv.URL, 10*time.Second)
	if _, err := o.Generate(context.Background(), &provider.Request{
		Messages:  []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
		MaxTokens: 100,
	}); err != nil {
		t.Fatalf("generate: %v", err)
	}
}

// TestGenerateNon2xxReturnsError 验证非 2xx 响应被转换为错误，
// 且错误信息中不得出现 API key（§17「错误信息不泄露凭据」）。
func TestGenerateNon2xxReturnsError(t *testing.T) {
	const secret = "sk-secret-key"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	defer srv.Close()

	o := New(secret, "gpt-4o", srv.URL, 10*time.Second)
	_, err := o.Generate(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error on non-2xx request")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatal("error message must not leak api key")
	}
}

// TestGenerateEmptyChoicesNoPanic 覆盖 choices 为空数组的场景
// （例如内容被安全策略拦截）。要求返回错误而非 panic（§20 invalid response）。
func TestGenerateEmptyChoicesNoPanic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[],"usage":{"prompt_tokens":1}}`))
	}))
	defer srv.Close()

	o := New("sk-test", "gpt-4o", srv.URL, 10*time.Second)
	_, err := o.Generate(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error for empty choices")
	}
}

// TestGenerateInvalidJSON 验证响应体不是合法 JSON 时返回错误，
// 避免脏数据被解析成空文本继续往下走（§20 invalid response）。
func TestGenerateInvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`not-json`))
	}))
	defer srv.Close()

	o := New("sk-test", "gpt-4o", srv.URL, 10*time.Second)
	if _, err := o.Generate(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	}); err == nil {
		t.Fatal("expected error for invalid json")
	}
}

// TestGenerateMissingAPIKey 验证缺少 API key 时在发请求前即失败，
// 对应 §20「missing api key」这类配置错误。
func TestGenerateMissingAPIKey(t *testing.T) {
	o := New("", "gpt-4o", "http://127.0.0.1:1", time.Second)
	if _, err := o.Generate(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	}); err == nil {
		t.Fatal("expected error when api key is empty")
	}
}

// TestGenerateMissingModel 验证缺少模型名时直接报错，
// 对应 §20「unsupported / invalid model configuration」。
func TestGenerateMissingModel(t *testing.T) {
	o := New("sk-test", "", "http://127.0.0.1:1", time.Second)
	if _, err := o.Generate(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	}); err == nil {
		t.Fatal("expected error when model is empty")
	}
}

// TestGenerateEmptyMessages 验证没有任何消息时不构造非法请求。
func TestGenerateEmptyMessages(t *testing.T) {
	o := New("sk-test", "gpt-4o", "http://127.0.0.1:1", time.Second)
	if _, err := o.Generate(context.Background(), &provider.Request{}); err == nil {
		t.Fatal("expected error when messages are empty")
	}
}

// TestGenerateContextCanceled 验证上层取消 context 时请求立即失败，
// 对应 §22「正确使用 context.Context」。
func TestGenerateContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()

	o := New("sk-test", "gpt-4o", srv.URL, 10*time.Second)
	if _, err := o.Generate(ctx, &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	}); err == nil {
		t.Fatal("expected error when context is canceled")
	}
}

// TestGenerateServerErrorTruncated 验证 5xx 响应体被 provider.Truncate 截断，
// 避免把超长内容整段塞进错误信息。
func TestGenerateServerErrorTruncated(t *testing.T) {
	big := strings.Repeat("x", 2000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(big))
	}))
	defer srv.Close()

	o := New("sk-test", "gpt-4o", srv.URL, 10*time.Second)
	_, err := o.Generate(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error on 500")
	}
	if len(err.Error()) > 700 {
		t.Fatalf("error message should be truncated, got %d chars", len(err.Error()))
	}
}

// TestNewDefaults 验证 New 的空值兜底：baseURL 为空时用官方默认值，
// timeout 非正数时回落到 120s。
func TestNewDefaults(t *testing.T) {
	o := New("k", "m", "", 0)
	if o.BaseURL != defaultBaseURL {
		t.Fatalf("expected default base url, got %q", o.BaseURL)
	}
	tr, ok := o.HTTPClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("expected http.Transport, got %T", o.HTTPClient.Transport)
	}
	if tr.ResponseHeaderTimeout != 120*time.Second {
		t.Fatalf("expected response header timeout 120s, got %v", tr.ResponseHeaderTimeout)
	}
	//if o.HTTPClient.Timeout != 120*time.Second {
	//	t.Fatalf("expected 120s default timeout, got %v", o.HTTPClient.Timeout)
	//}
}

// TestOpenStreamSuccess 校验流式链路：请求体必须带 stream 与 stream_options，
// 多段增量应逐段交付，[DONE] 转为 io.EOF。
func TestOpenStreamSuccess(t *testing.T) {
	var gotBody chatRequest
	var gotAccept string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAccept = r.Header.Get("Accept")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("unmarshal request body: %v", err)
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)

		// 模拟真实上游：首段只带 role，中间逐段增量，
		// 末尾带 finish_reason 与 usage，最后以 [DONE] 收尾。
		w.Write([]byte(`data: {"choices":[{"delta":{"role":"assistant"},"index":0}]}` + "\n\n"))
		w.Write([]byte(`data: {"choices":[{"delta":{"content":"你好"},"index":0}]}` + "\n\n"))
		w.Write([]byte(`data: {"choices":[{"delta":{"content":"，世界"},"index":0}]}` + "\n\n"))
		w.Write([]byte(`data: {"choices":[{"delta":{"role":"assistant"},"finish_reason":"stop","index":0}],"usage":{"prompt_tokens":5,"completion_tokens":8,"total_tokens":13}}` + "\n\n"))
		w.Write([]byte(`data: {"choices":[],"usage":{"prompt_tokens":5,"completion_tokens":8,"total_tokens":13}}` + "\n\n"))
		w.Write([]byte(`data: [DONE]` + "\n\n"))
	}))
	defer srv.Close()

	o := New("sk-test", "gpt-4o", srv.URL, 10*time.Second)
	stream, err := o.OpenStream(context.Background(), &provider.Request{
		Messages:  []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
		MaxTokens: 128,
	})
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer stream.Close()

	// 请求体必须显式开启流式并请求用量，否则拿不到 usage。
	if !gotBody.Stream {
		t.Fatal("request must set stream=true")
	}
	if gotBody.StreamOptions == nil || !gotBody.StreamOptions.IncludeUsage {
		t.Fatal("request must set stream_options.include_usage=true")
	}
	if gotAccept != "text/event-stream" {
		t.Errorf("Accept = %q, want text/event-stream", gotAccept)
	}

	var (
		texts        []string
		finishReason string
		usage        *provider.Usage
	)
	for {
		ev, err := stream.Recv()
		// [DONE] 必须被翻译成 io.EOF，而不是解析错误。
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("recv: %v", err)
		}
		if ev.Text != "" {
			texts = append(texts, ev.Text)
		}
		if ev.FinishReason != "" {
			finishReason = ev.FinishReason
		}
		if ev.Usage != nil {
			usage = ev.Usage
		}
	}

	// 首段只带 role，必须被跳过，不产生空文本事件。
	if len(texts) != 2 {
		t.Fatalf("got %d text events, want 2: %v", len(texts), texts)
	}
	if strings.Join(texts, "") != "你好，世界" {
		t.Errorf("joined text = %q", strings.Join(texts, ""))
	}
	if finishReason != "stop" {
		t.Errorf("finishReason = %q, want stop", finishReason)
	}
	if usage == nil || usage.TotalTokens != 13 {
		t.Errorf("usage = %+v, want total 13", usage)
	}
}

// TestOpenStreamDoneIsEOF 校验仅含 [DONE] 的流立即以 io.EOF 结束。
func TestOpenStreamDoneIsEOF(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	o := New("sk-test", "gpt-4o", srv.URL, 10*time.Second)
	stream, err := o.OpenStream(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer stream.Close()

	if _, err := stream.Recv(); err != io.EOF {
		t.Fatalf("Recv err = %v, want io.EOF", err)
	}
}

// TestOpenStreamHTTPError 校验非 2xx 时在 OpenStream 阶段即失败，
// 不会把错误 JSON 当成事件交给上层。
func TestOpenStreamHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"error":{"message":"rate limited"}}`))
	}))
	defer srv.Close()

	o := New("sk-test", "gpt-4o", srv.URL, 10*time.Second)
	_, err := o.OpenStream(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error on non-2xx response")
	}
	if !strings.Contains(err.Error(), "429") {
		t.Errorf("error should contain status code, got: %v", err)
	}
}

// TestOpenStreamInvalidJSON 校验事件负载非法时返回解析错误，而非静默跳过，
// 避免用户拿到残缺回答却无从察觉。
func TestOpenStreamInvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("data: {not json}\n\n"))
	}))
	defer srv.Close()

	o := New("sk-test", "gpt-4o", srv.URL, 10*time.Second)
	stream, err := o.OpenStream(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer stream.Close()

	if _, err := stream.Recv(); err == nil {
		t.Fatal("expected parse error on invalid json chunk")
	} else if err == io.EOF {
		t.Fatal("invalid json must not be treated as normal EOF")
	}
}

// TestOpenStreamCloseIdempotent 校验 Close 可重复调用而不报错，
// 这是 defer 与显式关闭同时存在时的必要保证。
func TestOpenStreamCloseIdempotent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	o := New("sk-test", "gpt-4o", srv.URL, 10*time.Second)
	stream, err := o.OpenStream(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("first close: %v", err)
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("second close should be no-op, got: %v", err)
	}
}

// TestOpenStreamMissingConfig 校验缺少 key 或模型时在发请求前失败。
func TestOpenStreamMissingConfig(t *testing.T) {
	cases := []struct {
		name  string
		key   string
		model string
	}{
		{"missing key", "", "gpt-4o"},
		{"missing model", "sk-test", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := New(tc.key, tc.model, "http://127.0.0.1:1", 10*time.Second)
			_, err := o.OpenStream(context.Background(), &provider.Request{
				Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
			})
			if err == nil {
				t.Fatal("expected error for missing config")
			}
		})
	}
}

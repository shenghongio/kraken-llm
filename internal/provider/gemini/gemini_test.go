package gemini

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

// testMessages 是各用例共用的两轮对话：一条用户消息、一条助手消息。
func testMessages() []provider.Message {
	return []provider.Message{
		{Role: provider.RoleUser, Content: "你好"},
		{Role: provider.RoleAssistant, Content: "你好，有什么可以帮你"},
		{Role: provider.RoleUser, Content: "解释一下 Pod"},
	}
}

// newTestServer 启动一个 httptest 服务并返回 Gemini 实例。
// 测试全部走本地假服务，不依赖真实 API Key 与网络。
func newTestServer(t *testing.T, handler http.HandlerFunc) (*Gemini, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	g := New("test-key", "gemini-3.5-flash-lite", srv.URL, 5*time.Second)
	return g, srv
}

// 成功场景：验证请求路径、密钥头、角色映射、字段名，以及响应归一化。
func TestGenerateSuccess(t *testing.T) {
	var gotPath string
	var gotKey string
	var body genRequest

	g, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-goog-api-key")
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &body); err != nil {
			t.Errorf("请求体不是合法 JSON: %v", err)
		}
		// 返回与真实 Gemini 一致的结构，含 thoughtSignature 字段以验证其被忽略
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{
			"candidates":[{"content":{"parts":[
				{"text":"Pod 是最小部署单元。","thoughtSignature":"abc123"}
			],"role":"model"},"finishReason":"STOP"}],
			"usageMetadata":{"promptTokenCount":6,"candidatesTokenCount":40,"totalTokenCount":46}
		}`)
	})

	resp, err := g.Generate(context.Background(), &provider.Request{
		Messages:    testMessages(),
		MaxTokens:   256,
		Temperature: 0.2,
	})
	if err != nil {
		t.Fatalf("Generate 返回错误: %v", err)
	}

	// 响应文本必须只包含 text 字段，不含 thoughtSignature
	if resp.Text != "Pod 是最小部署单元。" {
		t.Errorf("文本 = %q, 期望 %q", resp.Text, "Pod 是最小部署单元。")
	}
	// 用量字段名是 camelCase，需正确映射到统一的 Usage
	if resp.Usage.InputTokens != 6 || resp.Usage.OutputTokens != 40 || resp.Usage.TotalTokens != 46 {
		t.Errorf("用量映射错误: %+v", resp.Usage)
	}

	// 路径必须带 models/ 前缀与 :generateContent 后缀
	wantPath := "/models/gemini-3.5-flash-lite:generateContent"
	if gotPath != wantPath {
		t.Errorf("请求路径 = %q, 期望 %q", gotPath, wantPath)
	}
	// 密钥必须走头而非 URL 参数
	if gotKey != "test-key" {
		t.Errorf("x-goog-api-key = %q, 期望 test-key", gotKey)
	}

	// 助手角色必须映射为 model，而不是 assistant
	if len(body.Contents) != 3 {
		t.Fatalf("contents 条数 = %d, 期望 3", len(body.Contents))
	}
	if body.Contents[0].Role != "user" {
		t.Errorf("第 1 条角色 = %q, 期望 user", body.Contents[0].Role)
	}
	if body.Contents[1].Role != "model" {
		t.Errorf("第 2 条角色 = %q, 期望 model", body.Contents[1].Role)
	}
	// maxOutputTokens 不能被省略
	if body.GenerationConfig == nil || body.GenerationConfig.MaxOutputTokens != 256 {
		t.Errorf("maxOutputTokens 未正确下发: %+v", body.GenerationConfig)
	}
}

// 系统提示词必须走独立的 systemInstruction，不能混进 contents。
func TestGenerateSystemInstruction(t *testing.T) {
	var body genRequest

	g, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		json.Unmarshal(data, &body)
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"ok"}],"role":"model"}}]}`)
	})

	_, err := g.Generate(context.Background(), &provider.Request{
		SystemInstruction: "你是简洁的助手",
		Messages:          []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
		MaxTokens:         128,
	})
	if err != nil {
		t.Fatalf("Generate 返回错误: %v", err)
	}
	if body.SystemInstruction == nil {
		t.Fatal("systemInstruction 未下发")
	}
	if body.SystemInstruction.Parts[0].Text != "你是简洁的助手" {
		t.Errorf("系统提示词 = %q", body.SystemInstruction.Parts[0].Text)
	}
	// contents 中不应出现系统提示词
	if len(body.Contents) != 1 {
		t.Errorf("contents 条数 = %d, 期望 1", len(body.Contents))
	}
}

// 多个文本 part 需拼接；非文本 part（无 text 字段）必须跳过。
func TestGenerateMultipleParts(t *testing.T) {
	g, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"candidates":[{"content":{"parts":[
			{"text":"第一段"},
			{"functionCall":{"name":"f","args":{}}},
			{"text":"第二段"}
		],"role":"model"}}]}`)
	})

	resp, err := g.Generate(context.Background(), &provider.Request{
		Messages:  []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
		MaxTokens: 128,
	})
	if err != nil {
		t.Fatalf("Generate 返回错误: %v", err)
	}
	if resp.Text != "第一段第二段" {
		t.Errorf("文本 = %q, 期望 第一段第二段", resp.Text)
	}
}

// 非 2xx 必须转为错误，并把响应体截断后带上。
func TestGenerateHTTPError(t *testing.T) {
	g, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":{"code":403,"message":"API key not valid"}}`)
	})

	_, err := g.Generate(context.Background(), &provider.Request{
		Messages:  []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
		MaxTokens: 128,
	})
	if err == nil {
		t.Fatal("期望返回错误, 实际为 nil")
	}
	if !strings.Contains(err.Error(), "403") {
		t.Errorf("错误信息未含状态码: %v", err)
	}
	if !strings.Contains(err.Error(), "API key not valid") {
		t.Errorf("错误信息未含响应体: %v", err)
	}
}

// candidates 为空通常是被安全策略拦截，必须返回错误而非下标越界 panic。
func TestGenerateEmptyCandidates(t *testing.T) {
	g, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"candidates":[]}`)
	})

	_, err := g.Generate(context.Background(), &provider.Request{
		Messages:  []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
		MaxTokens: 128,
	})
	if err == nil {
		t.Fatal("期望返回错误, 实际为 nil")
	}
	if !strings.Contains(err.Error(), "empty candidates") {
		t.Errorf("错误信息 = %v", err)
	}
}

// 非法 JSON 必须返回解析错误。
func TestGenerateInvalidJSON(t *testing.T) {
	g, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{not json`)
	})

	_, err := g.Generate(context.Background(), &provider.Request{
		Messages:  []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
		MaxTokens: 128,
	})
	if err == nil {
		t.Fatal("期望返回错误, 实际为 nil")
	}
	if !strings.Contains(err.Error(), "parse response") {
		t.Errorf("错误信息 = %v", err)
	}
}

// 前置校验：缺 key、缺模型、空消息都在发请求前失败，不产生网络调用。
func TestGenerateValidation(t *testing.T) {
	req := &provider.Request{
		Messages:  []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
		MaxTokens: 128,
	}

	noKey := New("", "m", "http://127.0.0.1:1", time.Second)
	if _, err := noKey.Generate(context.Background(), req); err == nil ||
		!strings.Contains(err.Error(), "missing api key") {
		t.Errorf("缺 key 时错误 = %v", err)
	}

	noModel := New("k", "", "http://127.0.0.1:1", time.Second)
	if _, err := noModel.Generate(context.Background(), req); err == nil ||
		!strings.Contains(err.Error(), "missing model") {
		t.Errorf("缺模型时错误 = %v", err)
	}

	g, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`)
	})
	if _, err := g.Generate(context.Background(), &provider.Request{MaxTokens: 128}); err == nil ||
		!strings.Contains(err.Error(), "empty messages") {
		t.Errorf("空消息时错误 = %v", err)
	}
}

// context 取消必须中断请求并返回错误。
func TestGenerateContextCanceled(t *testing.T) {
	g, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := g.Generate(ctx, &provider.Request{
		Messages:  []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
		MaxTokens: 128,
	}); err == nil {
		t.Fatal("期望返回取消错误, 实际为 nil")
	}
}

// 超长错误响应必须被截断，避免刷屏。
func TestGenerateErrorTruncated(t *testing.T) {
	long := strings.Repeat("x", 2000)
	g, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, long)
	})

	_, err := g.Generate(context.Background(), &provider.Request{
		Messages:  []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
		MaxTokens: 128,
	})
	if err == nil {
		t.Fatal("期望返回错误, 实际为 nil")
	}
	if len(err.Error()) > 600 {
		t.Errorf("错误信息未截断, 长度 = %d", len(err.Error()))
	}
}

// New 的默认值兜底：baseURL 为空用 Google 官方地址，timeout 非正数用 120 秒。
func TestNewDefaults(t *testing.T) {
	g := New("k", "m", "", 0)
	if g.BaseURL != defaultBaseURL {
		t.Errorf("BaseURL = %q, 期望 %q", g.BaseURL, defaultBaseURL)
	}
	//if g.HTTPClient.Timeout != 120*time.Second {
	//	t.Errorf("Timeout = %v, 期望 120s", g.HTTPClient.Timeout)
	//}
	tr, ok := g.HTTPClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("expected *http.Transport, got %T", g.HTTPClient.Transport)
	}
	if tr.ResponseHeaderTimeout != 120*time.Second {
		t.Errorf("ResponseHeaderTimeout = %v, 期望 120s", tr.ResponseHeaderTimeout)
	}
}

// Gemini 必须满足 provider.Provider 接口。
func TestImplementsProvider(t *testing.T) {
	var _ provider.Provider = New("k", "m", "", time.Second)
}

// TestOpenStreamSuccess 校验 Gemini 流式链路：
// 路径必须带 ?alt=sse（否则上游返回 JSON 数组而非事件流），
// 增量文本应逐段交付，用量只取非零段。
func TestOpenStreamSuccess(t *testing.T) {
	var (
		gotPath string
		gotRaw  string
		gotKey  string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotRaw = r.URL.RawQuery
		gotKey = r.Header.Get("x-goog-api-key")

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)

		// 模拟真实上游：多段增量文本，最后一段带 finishReason 与用量。
		w.Write([]byte(`data: {"candidates":[{"content":{"parts":[{"text":"你好"}],"role":"model"},"index":0}]}` + "\n\n"))
		w.Write([]byte(`data: {"candidates":[{"content":{"parts":[{"text":"，世界"}],"role":"model"},"index":0}]}` + "\n\n"))
		w.Write([]byte(`data: {"candidates":[{"content":{"parts":[{"text":"。"}],"role":"model"},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":9,"totalTokenCount":14}}` + "\n\n"))
	}))
	defer srv.Close()

	g := New("gm-test", "gemini-3.5-flash-lite", srv.URL, 10*time.Second)
	stream, err := g.OpenStream(context.Background(), &provider.Request{
		Messages:  []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
		MaxTokens: 128,
	})
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer stream.Close()

	// 非流式路径是 :generateContent，流式必须是 :streamGenerateContent + alt=sse。
	if gotPath != "/models/gemini-3.5-flash-lite:streamGenerateContent" {
		t.Fatalf("path = %q", gotPath)
	}
	// 缺少 alt=sse 时上游返回 JSON 数组，SSE 解析会立即失败。
	if gotRaw != "alt=sse" {
		t.Fatalf("raw query = %q, want alt=sse", gotRaw)
	}
	// 密钥只能走请求头，不得出现在 URL 中。
	if gotKey != "gm-test" {
		t.Fatalf("x-goog-api-key = %q", gotKey)
	}
	// 凭据不得泄漏到 query string。
	if strings.Contains(gotRaw, "gm-test") {
		t.Fatal("api key must not appear in query string")
	}

	var (
		texts    []string
		finished string
		usage    *provider.Usage
	)
	for {
		ev, err := stream.Recv()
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
			finished = ev.FinishReason
		}
		if ev.Usage != nil {
			usage = ev.Usage
		}
	}

	if len(texts) != 3 {
		t.Fatalf("got %d text events, want 3: %v", len(texts), texts)
	}
	if strings.Join(texts, "") != "你好，世界。" {
		t.Errorf("joined text = %q", strings.Join(texts, ""))
	}
	// Gemini 的结束原因是大写 STOP，与 OpenAI 兼容端点的小写 stop 不同。
	if finished != "STOP" {
		t.Errorf("finishReason = %q, want STOP", finished)
	}
	if usage == nil || usage.TotalTokens != 14 {
		t.Errorf("usage = %+v, want total 14", usage)
	}
}

// TestOpenStreamSkipsEmptyChunks 校验既无文本也无结束原因与用量的空段被跳过，
// 避免把心跳段或空 candidates 抛给上层产生空事件。
func TestOpenStreamSkipsEmptyChunks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		// 空 candidates 段不含任何有效信息，必须被跳过。
		w.Write([]byte(`data: {}` + "\n\n"))
		w.Write([]byte(`data: {"candidates":[]}` + "\n\n"))
		w.Write([]byte(`data: {"candidates":[{"content":{"parts":[{"text":"ok"}]},"index":0}]}` + "\n\n"))
	}))
	defer srv.Close()

	g := New("gm-test", "gemini-3.5-flash-lite", srv.URL, 10*time.Second)
	stream, err := g.OpenStream(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer stream.Close()

	ev, err := stream.Recv()
	if err != nil {
		t.Fatalf("recv: %v", err)
	}
	// 第一个有效事件应是 ok，而不是空事件。
	if ev.Text != "ok" {
		t.Errorf("first text = %q, want ok", ev.Text)
	}
}

// TestOpenStreamHTTPError 校验非 2xx 时在 OpenStream 阶段即失败。
func TestOpenStreamHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error":{"code":403,"message":"API key not valid"}}`))
	}))
	defer srv.Close()

	g := New("gm-test", "gemini-3.5-flash-lite", srv.URL, 10*time.Second)
	_, err := g.OpenStream(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error on non-2xx response")
	}
	if !strings.Contains(err.Error(), "403") {
		t.Errorf("error should contain status code, got: %v", err)
	}
}

// TestOpenStreamInvalidJSON 校验非法负载返回解析错误而非静默跳过。
func TestOpenStreamInvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("data: {broken\n\n"))
	}))
	defer srv.Close()

	g := New("gm-test", "gemini-3.5-flash-lite", srv.URL, 10*time.Second)
	stream, err := g.OpenStream(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer stream.Close()

	if _, err := stream.Recv(); err == nil || err == io.EOF {
		t.Fatalf("invalid json must return parse error, got: %v", err)
	}
}

// TestOpenStreamNonTextPartsSkipped 校验非纯文本 part（如 thoughtSignature、
// functionCall）被跳过，只拼接 text，与非流式实现保持一致。
func TestOpenStreamNonTextPartsSkipped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`data: {"candidates":[{"content":{"parts":[{"text":"答案"},{"thoughtSignature":"abc"}],"role":"model"},"index":0}]}` + "\n\n"))
	}))
	defer srv.Close()

	g := New("gm-test", "gemini-3.5-flash-lite", srv.URL, 10*time.Second)
	stream, err := g.OpenStream(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer stream.Close()

	ev, err := stream.Recv()
	if err != nil {
		t.Fatalf("recv: %v", err)
	}
	// thoughtSignature 不应混入输出文本。
	if ev.Text != "答案" {
		t.Errorf("text = %q, want 答案", ev.Text)
	}
}

// TestOpenStreamCloseIdempotent 校验 Close 可重复调用。
func TestOpenStreamCloseIdempotent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`data: {"candidates":[]}` + "\n\n"))
	}))
	defer srv.Close()

	g := New("gm-test", "gemini-3.5-flash-lite", srv.URL, 10*time.Second)
	stream, err := g.OpenStream(context.Background(), &provider.Request{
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

// TestOpenStreamValidation 校验缺少 key 或模型时在发请求前失败。
func TestOpenStreamValidation(t *testing.T) {
	g := New("", "gemini-3.5-flash-lite", "http://127.0.0.1:1", 10*time.Second)
	if _, err := g.OpenStream(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	}); err == nil {
		t.Fatal("expected error for missing api key")
	}

	g = New("gm-test", "", "http://127.0.0.1:1", 10*time.Second)
	if _, err := g.OpenStream(context.Background(), &provider.Request{
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "hi"}},
	}); err == nil {
		t.Fatal("expected error for missing model")
	}
}

// TestOpenStreamEmptyMessages 校验空对话在发请求前被拦截。
func TestOpenStreamEmptyMessages(t *testing.T) {
	g := New("gm-test", "gemini-3.5-flash-lite", "http://127.0.0.1:1", 10*time.Second)
	_, err := g.OpenStream(context.Background(), &provider.Request{})
	if err == nil {
		t.Fatal("expected error for empty messages")
	}
}

// TestGeminiImplementsStreamingProvider 编译期断言之外，再用运行时断言确认
// *Gemini 满足 StreamingProvider，避免断言被误删后静默退化。
func TestGeminiImplementsStreamingProvider(t *testing.T) {
	var p provider.Provider = New("k", "m", "", time.Second)
	if _, ok := p.(provider.StreamingProvider); !ok {
		t.Fatal("*Gemini must implement StreamingProvider")
	}
}

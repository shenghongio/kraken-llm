package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/shenghongio/kraken-llm/internal/provider"
)

// 编译期断言：*OpenAI 实现了 provider.Provider 接口。
// 一旦接口签名变更，这里会立即编译失败。
var (
	_ provider.Provider          = (*OpenAI)(nil)
	_ provider.StreamingProvider = (*OpenAI)(nil)
)

// OpenAI 官方 API 的默认基础配置地址
// 接入其他官方 OpenAI兼容端点 (火山方舟)时，通过BaseURL 配置覆盖即可
const defaultBaseURL = "https://api.openai.com/v1"

// OpenAI 是 OpenAI 兼容协议（/chat/completions）的 Provider 实现。
// 同一份代码可服务 OpenAI 官方与火山方舟等官方兼容端点，
// 差异仅体现在 BaseURL 与 APIKey（§2.3 Provider Independence）
type OpenAI struct {
	APIKey     string
	Model      string
	BaseURL    string
	HTTPClient *http.Client
	// timeout 是非流式请求(Generate)的总超时，流式正文不限时
	timeout time.Duration
}

// New 构造一个 Provider 实例。
// baseURL 为空时回落到 OpenAI 官方地址；
// timeout 非正数时回落到 120 秒，防止请求无限挂起（§20 超时处理）。
func New(apiKey, modelName, baseURL string, timeout time.Duration) *OpenAI {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	// http.Client.Timeout 是「总超时」，覆盖从建立连接到读完整个响应体的时长。
	// 流式请求的正文是持续不断的 SSE 流，总时长不固定，用它会在长回复中途
	// 被误杀（context deadline exceeded while reading body）。
	// 因此拆成两层：
	//   - Transport.ResponseHeaderTimeout 兜底「响应头迟迟不来」的挂起；
	//   - 流式正文不设总时限，交给上层 context（Ctrl+C）取消；
	//   - 非流式在 Generate 内用 context.WithTimeout 保持原有总超时语义
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = timeout
	return &OpenAI{
		APIKey:     apiKey,
		Model:      modelName,
		BaseURL:    baseURL,
		HTTPClient: &http.Client{Transport: transport},
		timeout:    timeout,
	}
}

// chatMessage 是 OpenAI messages 数组中的单条消息
type chatMessage struct {
	Role        string              `json:"role"`
	Content     string              `json:"content"`
	ToolsCalls  []provider.ToolCall `json:"tools_calls,omitempty"`
	ToolCallsID string              `json:"tool_calls_id,omitempty"`
}

// chatRequest 是 /chat/completions 的请求体。
// MaxTokens 的字段名必须是复数 max_tokens：写成单数会被 API 静默忽略，
// 导致配置的最大输出 token 不生效，直接影响成本（§2.4 Token Efficiency）
type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
	Temperature float64       `json:"temperature,omitempty"`
	// Stream 为真实上游以SSE事件流返回，而非一次性JSON
	Stream bool `json:"stream,omitempty"`
	// StreamOptions 让上游在流末尾附带usage
	StreamOptions *streamOptions `json:"stream_options,omitempty"`
	// Params 是 Provider 级透传参数（如 reasoning_effort / thinking / service_tier），
	// 序列化时由 MarshalJSON 平铺到 body 顶层。
	Params map[string]string `json:"-"`
	// TopP 是核采样参数；OpenAI 协议无 top_k，故此处不加 TopK。
	TopP  float64         `json:"top_p,omitempty"`
	Tools []provider.Tool `json:"tool,omitempty"`
}

// MarshalJSON吧Params 平铺到请求体顶层，与股东字段合并，
// 固定字段优先: Params中与固定字段同名的键会被跳过.
// 避免透传覆盖 model / max_tokens 等核心字段。
func (r *chatRequest) MarshalJSON() ([]byte, error) {
	type alias chatRequest //别名不携带方法，避免递归调用自身
	base, err := json.Marshal(alias(*r))
	if err != nil {
		return nil, err
	}
	if len(r.Params) == 0 {
		return base, nil
	}
	var m map[string]any
	if err := json.Unmarshal(base, &m); err != nil {
		return nil, err
	}
	for k, v := range r.Params {
		if _, exists := m[k]; exists {
			continue
		}
		// thinking 在 ark（火山方舟）协议里是对象类型 openapi.Thinking，
		// 而非字符串：{"type":"enabled"}。config 里透传的是字符串值，
		// 这里做字符串 → 对象的协议转换；其余参数照常平铺字符串。
		if k == "thinking" {
			m[k] = map[string]string{"type": v}
			continue
		}
		m[k] = v
	}
	return json.Marshal(m)
}

// streamOptions 是流式请求的附加选项
type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// chatResponse 是 /chat/completions 的响应体，只声明本版需要的字段。
// Provider 私有结构留在本包内，不污染共享层（§5）。
type chatResponse struct {
	Choices []struct {
		Message struct {
			// Content 有两种形态：
			//   - 纯文本模型：字符串，如 "hello"
			//   - 深度思考模型（thinking: enabled）：数组，
			//     [{"type":"text","text":"..."},{"type":"thought","signature":"...","summary":[...]}]
			// 用 RawMessage 保留原始 JSON，统一交给 contentText 提取正文，
			// 避免声明为 string 时数组形态直接 Unmarshal 报错。
			Content json.RawMessage `json:"content"`
			// ToolCalls 仅在 function call 场景出现。provider.ToolCall 的 JSON 字段名
			// （id/type/function/name/arguments）与 OpenAI 兼容协议天然一致，
			// 直接复用共享层结构，无需再定义包内私有结构。
			ToolCalls []provider.ToolCall `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

// contentBlock 是深度思考模式下content 数组的单个元素
// 本版只提取正文 text 块，thought 块的 summary 仅声明结构占位，
// 暂不并入正文（思考内容是否展示留待 V0.5）
type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
	// summary 是 thought 块的思考摘要，本版不读取内容，仅保证结构兼容。
	Summary json.RawMessage `json:"summary"`
}

// contentText 从 content 的 RawMessage 提取正文文本：
//   - 字符串形态：原样返回（纯文本模型）；
//   - 数组形态：只拼接 type == "text" 的块，thought 块忽略；
//   - null / 空 / 无法识别的形态：保守返回空串，不报错。
func contentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var blocks []contentBlock
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return ""
	}
	var b strings.Builder
	for _, blk := range blocks {
		if blk.Type == "text" {
			b.WriteString(blk.Text)
		}
	}
	return b.String()
}

// streamChunk 是流式响应中的单段，增量文本在 choices[0].delta.content 上。
type streamChunk struct {
	Choices []struct {
		Delta struct {
			// Content 与 chatResponse.Message.Content 同源：纯文本模型是字符串，
			// 深度思考模型可能是含 thought 块的数组，统一用 contentText 提取。
			Content json.RawMessage `json:"content"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

// Generate 发起一次非流式对话请求，把统一的 provider.Request
// 翻译为 OpenAI 协议，并把结果归一化回 provider.Response。
// 流式版本见 OpenStream，两者共享 buildRequest 与错误处理约定。
func (o *OpenAI) Generate(ctx context.Context, req *provider.Request) (*provider.Response, error) {
	// 非流式正文一次性读完，用总超时兜底，防止上游发完响应后卡住不发body
	// 外部 ctx 若已有更早 deadline，WithTimeout 会自动取两者中更早的那个。
	ctx, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()
	// 凭据与模型缺失属于配置错误，应在发请求前就失败
	if o.APIKey == "" {
		return nil, fmt.Errorf("openai: missing openai_api_key")
	}
	if o.Model == "" {
		return nil, fmt.Errorf("openai: missing openai_model")
	}
	body, err := o.buildRequest(req, false)
	if err != nil {
		return nil, fmt.Errorf("openai: marshal request: %w", err)
	}
	payload, err := json.Marshal(body)
	url := o.BaseURL + "/chat/completions"
	// 绑定 ctx，使上层取消或超时可以真正中断在途请求
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewBuffer(payload))
	if err != nil {
		return nil, fmt.Errorf("openai: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	// API key 只走 Authorization 头，绝不拼进 URL，避免出现在日志里
	httpReq.Header.Set("Authorization", "Bearer "+o.APIKey)
	resp, err := o.HTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("openai: do request: %w", err)
	}
	// 及时释放连接，避免连接与 goroutine 泄漏
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("openai: read response: %w", err)
	}

	// 非 2xx 转为错误；响应体用 Truncate 截断，避免把超长内容塞进错误信息。
	// 错误信息不得包含 API key
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("openai: api status %d: %s", resp.StatusCode, provider.Truncate(data, 512))
	}
	var cr chatResponse
	if err := json.Unmarshal(data, &cr); err != nil {
		return nil, fmt.Errorf("openai: parse response: %w", err)
	}
	// choices 为空（如被安全策略拦截）必须返回错误而非下标越界 panic
	if len(cr.Choices) == 0 {
		return nil, fmt.Errorf("openai: empty choices")
	}

	return &provider.Response{
		Text:         contentText(cr.Choices[0].Message.Content),
		FinishReason: cr.Choices[0].FinishReason,
		// ToolCalls 直接透传：OpenAI 兼容协议的 tool_calls 与共享层 ToolCall 同构。
		ToolCalls: cr.Choices[0].Message.ToolCalls,
		Usage: provider.Usage{
			InputTokens:  cr.Usage.PromptTokens,
			OutputTokens: cr.Usage.CompletionTokens,
			TotalTokens:  cr.Usage.TotalTokens,
		},
	}, nil
}

// buildRequest 把统一的 provider.Request 翻译成 OpenAI 协议请求体。
// 非流式与流式共用，避免两处字段漂移。
func (o *OpenAI) buildRequest(req *provider.Request, stream bool) (*chatRequest, error) {
	body := &chatRequest{
		Model:       o.Model,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
		TopP:        req.TopP,
		Params:      req.Params,
		Tools:       req.Tools,
	}
	// 流式时必须显式请求用量，否则末尾不带 usage，无法统计 token。
	if stream {
		body.Stream = true
		body.StreamOptions = &streamOptions{IncludeUsage: true}
	}
	// 系统提示词作为独立的 system 消息置于最前，不混入对话历史。
	if req.SystemInstruction != "" {
		body.Messages = append(body.Messages, chatMessage{
			Role:    "system",
			Content: req.SystemInstruction,
		})
	}
	// provider.RoleAssistant 映射为 OpenAI 的 assistant，其余按 user 处理。
	for _, m := range req.Messages {
		//role := "user"
		//if m.Role == provider.RoleAssistant {
		//	role = "assistant"
		//}
		//body.Messages = append(body.Messages, chatMessage{Role: role, Content: m.Content})
		body.Messages = append(body.Messages, chatMessage{
			Role:        mapRole(m.Role),
			Content:     m.Content,
			ToolsCalls:  m.ToolCalls,
			ToolCallsID: m.ToolCallID,
		})
	}
	// 空消息会构造非法请求，提前拦截。
	if len(body.Messages) == 0 {
		return nil, fmt.Errorf("openai: empty messages")
	}
	return body, nil
}

// mapRole 吧共享层Role映射为 openAI协议角色
func mapRole(r provider.Role) string {
	switch r {
	case provider.RoleSystem:
		return "system"
	case provider.RoleAssistant:
		return "assistant"
	case provider.RoleTool:
		return "tool"
	default:
		return "user"
	}
}

// openaiStream 实现 provider.Stream，从 SSE 事件流中逐段取文本。
type openaiStream struct {
	reader *provider.SSEReader
	body   io.ReadCloser
	done   bool
	closed bool
}

// Recv 返回下一个增量事件。io.EOF 表示流正常结束。
func (s *openaiStream) Recv() (*provider.StreamEvent, error) {
	if s.done {
		return nil, io.EOF
	}
	for {
		ev, err := s.reader.Next()
		if err != nil {
			// io.EOF 说明上游关闭且未发 [DONE]，按正常结束处理。
			return nil, err
		}

		// [DONE] 是结束标记而非 JSON，必须在解析前单独判断。
		if ev.Data == "[DONE]" {
			s.done = true
			return nil, io.EOF
		}

		var chunk streamChunk
		if err := json.Unmarshal([]byte(ev.Data), &chunk); err != nil {
			// 解析失败说明协议不符，不能静默丢弃。
			return nil, fmt.Errorf("openai: parse stream chunk: %w", err)
		}

		out := &provider.StreamEvent{}
		// 首段可能只带 role 而无 content，此时 Text 为空属正常。
		if len(chunk.Choices) > 0 {
			out.Text = contentText(chunk.Choices[0].Delta.Content)
			out.FinishReason = chunk.Choices[0].FinishReason
		}
		// 用量仅出现一次，部分端点会单独发一段 choices 为空的用量段。
		if chunk.Usage != nil {
			out.Usage = &provider.Usage{
				InputTokens:  chunk.Usage.PromptTokens,
				OutputTokens: chunk.Usage.CompletionTokens,
				TotalTokens:  chunk.Usage.TotalTokens,
			}
		}
		// 无文本、无结束原因、无用量的段对上层无意义，继续读下一段。
		if out.Text == "" && out.FinishReason == "" && out.Usage == nil {
			continue
		}
		return out, nil
	}
}

// Close 释放 HTTP 响应体。幂等，可安全重复调用。
func (s *openaiStream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	return s.body.Close()
}

// OpenStream 发起流式请求并返回读取端。
// OpenAI 官方与火山方舟共用此实现，二者都是 /chat/completions 兼容协议。
func (o *OpenAI) OpenStream(ctx context.Context, req *provider.Request) (provider.Stream, error) {
	if o.APIKey == "" {
		return nil, fmt.Errorf("openai: missing api key")
	}
	if o.Model == "" {
		return nil, fmt.Errorf("openai: missing model")
	}

	body, err := o.buildRequest(req, true)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("openai: marshal request: %w", err)
	}

	url := o.BaseURL + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewBuffer(payload))
	if err != nil {
		return nil, fmt.Errorf("openai: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	// 密钥只走 Authorization 头，不拼进 URL。
	httpReq.Header.Set("Authorization", "Bearer "+o.APIKey)

	resp, err := o.HTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("openai: do request: %w", err)
	}
	// 非 2xx 时响应体不是事件流，读出后作为错误信息并关闭。
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("openai: api status %d: %s", resp.StatusCode, provider.Truncate(data, 512))
	}

	return &openaiStream{
		reader: provider.NewSSEReader(resp.Body),
		body:   resp.Body,
	}, nil
}

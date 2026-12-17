package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/shenghongio/kraken-llm/internal/provider"
)

// 编译期断言：*OpenAI 实现了 provider.Provider 接口。
// 一旦接口签名变更，这里会立即编译失败。
var _ provider.Provider = (*OpenAI)(nil)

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
	return &OpenAI{
		APIKey:     apiKey,
		Model:      modelName,
		BaseURL:    baseURL,
		HTTPClient: &http.Client{Timeout: timeout},
	}
}

// chatMessage 是 OpenAI messages 数组中的单条消息
type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// chatRequest 是 /chat/completions 的请求体。
// MaxTokens 的字段名必须是复数 max_tokens：写成单数会被 API 静默忽略，
// 导致配置的最大输出 token 不生效，直接影响成本（§2.4 Token Efficiency）
type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
	Temperature float64       `json:"temperature,omitempty"`
}

// chatResponse 是 /chat/completions 的响应体，只声明本版需要的字段。
// Provider 私有结构留在本包内，不污染共享层（§5）。
type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

// Generate 发起一次非流式对话请求，把统一的 provider.Request
// 翻译为 OpenAI 协议，并把结果归一化回 provider.Response。
// 流式能力属 V0.2，本版刻意不实现（§5 不强迫 Provider 支持未实现能力）。
func (o *OpenAI) Generate(ctx context.Context, req *provider.Request) (*provider.Response, error) {
	// 凭据与模型缺失属于配置错误，应在发请求前就失败
	if o.APIKey == "" {
		return nil, fmt.Errorf("openai: missing openai_api_key")
	}
	if o.Model == "" {
		return nil, fmt.Errorf("openai: missing openai_model")
	}
	body := chatRequest{
		Model:       o.Model,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
	}

	// 系统提示词作为独立的 system 消息置于最前，
	// 而非混入对话历史，避免把协议差异泄漏到上层
	if req.SystemInstruction != "" {
		body.Messages = append(body.Messages, chatMessage{
			Role:    "system",
			Content: req.SystemInstruction,
		})
	}
	// provider.RoleAssistant 映射为 OpenAI 的 "assistant"，
	// 其余一律按 "user" 处理。
	for _, m := range req.Messages {
		role := "user"
		if m.Role == provider.RoleAssistant {
			role = "assistant"
		}
		body.Messages = append(body.Messages, chatMessage{Role: role, Content: m.Content})
	}
	// 空消息会构造非法请求，提前拦截
	if len(body.Messages) == 0 {
		return nil, fmt.Errorf("openai: empty messages")
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("openai: marshal request: %w", err)
	}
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

	// TODO: 已知待完善点：未处理 finish_reason（如 length 截断、content_filter）， 未处理多 choices，也未统计真实耗时（§18 用量与状态字段）。
	return &provider.Response{
		Text: cr.Choices[0].Message.Content,
		Usage: provider.Usage{
			InputTokens:  cr.Usage.PromptTokens,
			OutputTokens: cr.Usage.CompletionTokens,
			TotalTokens:  cr.Usage.TotalTokens,
		},
	}, nil
}

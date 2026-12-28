package gemini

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

// 编译期断言：*Gemini 实现了 provider.Provider 接口。
var (
	_ provider.Provider          = (*Gemini)(nil)
	_ provider.StreamingProvider = (*Gemini)(nil)
)

// defaultBaseURL 是 Google AI Studio 的 Generative Language API 默认地址。
// 注意路径中包含 /v1beta，调用时在其后拼接 /models/{name}:generateContent。
const defaultBaseURL = "https://generativelanguage.googleapis.com/v1beta"

// Gemini 是 Google Gemini 原生协议（:generateContent）的 Provider 实现。
// 与 OpenAI 的差异有三处：密钥走 x-goog-api-key 头、assistant 角色名为 model、
// 用量字段名为 camelCase，这些差异全部在本包内消化，不泄漏到共享层。
type Gemini struct {
	APIKey     string
	Model      string
	BaseURL    string
	HTTPClient *http.Client
	// timeout 是非流式请求（Generate）的总超时；流式正文不限时
	timeout time.Duration
}

// New 构造 Provider 实例。baseURL 为空时回落到 Google 官方地址；
// timeout 非正数时回落到 120 秒，防止请求无限挂起。
func New(apiKey, modelName, baseURL string, timeout time.Duration) *Gemini {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = timeout
	return &Gemini{
		APIKey:     apiKey,
		Model:      modelName,
		BaseURL:    baseURL,
		HTTPClient: &http.Client{Transport: transport},
		timeout:    timeout,
	}
}

// part 是 Gemini 内容中的一段。Gemini 的 part 可以是文本，也可以是函数调用、
// 内联数据等，本版只消费文本，其余类型解析后忽略。
type part struct {
	Text string `json:"text,omitempty"`
}

// content 是对话中的一轮内容。Gemini 用 "model" 表示助手角色。
type content struct {
	Role  string `json:"role,omitempty"`
	Parts []part `json:"parts"`
}

// generationConfig 是生成参数，maxOutputTokens 对应 OpenAI 的 max_tokens。
// 字段不可省略，否则上游使用自身默认上限，输出长度与成本不可控。
type generationConfig struct {
	MaxOutputTokens int     `json:"maxOutputTokens,omitempty"`
	Temperature     float64 `json:"temperature,omitempty"`
	TopP            float64 `json:"topP,omitempty"` // Gemini 命名 topP
	TopK            int     `json:"topK,omitempty"` // Gemini 独有
}

// genRequest 是 :generateContent 的请求体。
// 系统提示词走独立的 systemInstruction，不混入对话历史。
type genRequest struct {
	Contents          []content         `json:"contents"`
	SystemInstruction *content          `json:"systemInstruction,omitempty"`
	GenerationConfig  *generationConfig `json:"generationConfig,omitempty"`
	// service_tier 是 Gemini 顶层字段（在 generationConfig 之外），
	// 由 applyParams 从 Params 提取。取值 flex / standard / priority。
	ServiceTier string `json:"serviceTier,omitempty"`
}

// genResponse 是 :generateContent 的响应体，只声明本版需要的字段。
type genResponse struct {
	Candidates []struct {
		Content struct {
			Parts []part `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		TotalTokenCount      int `json:"totalTokenCount"`
	} `json:"usageMetadata"`
}

// Generate 发起一次非流式对话请求，把统一的 provider.Request 翻译为
// Gemini 协议，并把结果归一化回 provider.Response。
func (g *Gemini) Generate(ctx context.Context, req *provider.Request) (*provider.Response, error) {
	// 非流式正文一次性读完，用总超时兜底；外部 ctx 更早时取更早者。
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	// 凭据与模型缺失属于配置错误，在发请求前就失败
	if g.APIKey == "" {
		return nil, fmt.Errorf("gemini: missing api key")
	}
	if g.Model == "" {
		return nil, fmt.Errorf("gemini: missing model")
	}
	body, err := g.buildBody(req)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(body)

	// 模型名由用户以裸名配置，此处补上 models/ 前缀
	url := g.BaseURL + "/models/" + g.Model + ":generateContent"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewBuffer(payload))
	if err != nil {
		return nil, fmt.Errorf("gemini: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	// 密钥走请求头而非 URL 查询参数，避免出现在日志与代理记录中
	httpReq.Header.Set("x-goog-api-key", g.APIKey)

	resp, err := g.HTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("gemini: do request: %w", err)
	}
	// 及时释放连接，避免连接与 goroutine 泄漏
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("gemini: read response: %w", err)
	}
	// 非 2xx 转为错误，响应体截断后附在错误信息中，避免超长内容刷屏
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("gemini: api status %d: %s", resp.StatusCode, provider.Truncate(data, 512))
	}

	var gr genResponse
	if err := json.Unmarshal(data, &gr); err != nil {
		return nil, fmt.Errorf("gemini: parse response: %w", err)
	}
	// candidates 为空通常意味着被安全策略拦截，必须返回错误而非下标越界
	if len(gr.Candidates) == 0 {
		return nil, fmt.Errorf("gemini: empty candidates")
	}

	// 只拼接纯文本 part，跳过 functionCall、inlineData 等非文本类型；
	// thoughtSignature 等思考字段不参与文本输出。
	var text string
	for _, p := range gr.Candidates[0].Content.Parts {
		if p.Text != "" {
			text += p.Text
		}
	}

	return &provider.Response{
		Text:         text,
		FinishReason: gr.Candidates[0].FinishReason,
		Usage: provider.Usage{
			InputTokens:  gr.UsageMetadata.PromptTokenCount,
			OutputTokens: gr.UsageMetadata.CandidatesTokenCount,
			TotalTokens:  gr.UsageMetadata.TotalTokenCount,
		},
	}, nil
}

// applyParams 把 Provider 级参数（req.Params）路由到 Gemini 的分层结构。
// Gemini 参数不全是顶层平铺：采样参数在 generationConfig 里，服务档位在顶层，
// 未来可能还有 thinkingConfig 等新层级。集中在这里路由，
// 后期新增枚举参数只需在此加一条 case，不用改上层结构。
// 未知参数报错而非静默忽略——分层协议下盲目平铺会发到错误层级。
func applyParams(body *genRequest, params map[string]string) error {
	for k, v := range params {
		if v == "" {
			continue
		}
		switch k {
		case "service_tier":
			body.ServiceTier = v
		// 后期新增枚举参数在这里加 case，例如：
		// case "thinking":
		//     body.ThinkingConfig = &thinkingConfig{...}
		default:
			return fmt.Errorf("gemini: unknown param %q", k)
		}
	}
	return nil
}

// buildBody 吧统一的provider.Request 翻译成Gemini请求体
// 非流式与流式共用一份构造逻辑，避免两条路径出现字段漂移
func (g *Gemini) buildBody(req *provider.Request) (*genRequest, error) {
	body := &genRequest{
		GenerationConfig: &generationConfig{
			MaxOutputTokens: req.MaxTokens,
			Temperature:     req.Temperature,
			TopP:            req.TopP,
			TopK:            req.TopK,
		},
	}
	// 枚举参数统一由 applyParams路由，替代逐个写死提取
	if err := applyParams(body, req.Params); err != nil {
		return nil, err
	}
	// 系统提示词走独立字段，不混入对话历史
	if req.SystemInstruction != "" {
		body.SystemInstruction = &content{
			Parts: []part{{Text: req.SystemInstruction}},
		}
	}
	// Gemini 的角色名与 OpenAI 不同：助手是 "model"，用户是 "user"
	for _, m := range req.Messages {
		role := "user"
		if m.Role == provider.RoleAssistant {
			role = "model"
		}
		body.Contents = append(body.Contents, content{
			Role:  role,
			Parts: []part{{Text: m.Content}},
		})
	}
	// 空对话会构造非法请求，提前拦截
	if len(body.Contents) == 0 {
		return nil, fmt.Errorf("gemini: empty messages")
	}
	return body, nil
}

// streamResponse 是：streamGenerateContent 的单响应
// 结构与genResponse 相同，只是每段只带增量内容。
type streamResponse struct {
	Candidates []struct {
		Content struct {
			Parts []part `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		TotalTokenCount      int `json:"totalTokenCount"`
	} `json:"usageMetadata"`
}

// geminiStream 实现provider.Stream，从SSE事件流中逐段获取文本
type geminiStream struct {
	reader *provider.SSEReader
	body   io.ReadCloser
	// closed 保证close 幂等，重复调用不会二次关闭底层连接
	closed bool
}

// Recv 返回下一个增量事件，io.EOF 表示流正常结束
func (s *geminiStream) Recv() (*provider.StreamEvent, error) {
	// 用循环而非直接返回：SSE 中可能存在心跳字段或不含候选的空段
	// 这类事件对上层无意义，跳过继续读下一段
	for {
		ev, err := s.reader.Next()
		if err != nil {
			// io.EOF 直接向上传递，由调用发视为正常结束
			return nil, err
		}
		var sr streamResponse
		if err := json.Unmarshal([]byte(ev.Data), &sr); err != nil {

			// 解析失败说明协议不负，不能静默丢弃
			// 否则会拿到残缺回答却无从察觉
			return nil, fmt.Errorf("gemini: parse stream chunk: %w", err)
		}
		out := &provider.StreamEvent{}

		// 拼接纯文本part 跳过 thoughtSignature,functionCall,等非文本类型,
		// 与非流式实现保持一致，否则同一回答在两种模式下内容会不同
		if len(sr.Candidates) > 0 {
			var text strings.Builder
			for _, p := range sr.Candidates[0].Content.Parts {
				if p.Text != "" {
					text.WriteString(p.Text)
				}
			}
			out.Text = text.String()
			out.FinishReason = sr.Candidates[0].FinishReason
		}

		// 用量只在流末尾出现一次，其余段全为零值.
		// 用TotalTokenCount > 0 判断可避免误报成 0 用量
		if sr.UsageMetadata.TotalTokenCount > 0 {
			out.Usage = &provider.Usage{
				InputTokens:  sr.UsageMetadata.PromptTokenCount,
				OutputTokens: sr.UsageMetadata.CandidatesTokenCount,
				TotalTokens:  sr.UsageMetadata.TotalTokenCount,
			}
		}

		// 三段信息都为空的段没有价值，继续读下一段
		if out.Text == "" && out.FinishReason == "" && out.Usage == nil {
			continue
		}
		return out, nil
	}
}

// Close 释放 HTTP响应体，幂等，可安全重复使用
func (s *geminiStream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	return s.body.Close()
}

// OpenStream 发起流式请求并返回读取端
// 关键细节：URL 必须带 ?alt=sse。若缺少该参数，Gemini 返回的是 JSON 数组
// 而非 SSE 事件流，解析会立即失败。注意这与非流式的 :generateContent 路径不同。
func (g *Gemini) OpenStream(ctx context.Context, req *provider.Request) (provider.Stream, error) {
	// 前置校验与非流式一致，配置错误不发请求
	if g.APIKey == "" {
		return nil, fmt.Errorf("gemini: missing api key")
	}
	if g.Model == "" {
		return nil, fmt.Errorf("gemini: missing model")
	}
	body, err := g.buildBody(req)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("gemini: marshal request: %w", err)
	}
	url := g.BaseURL + "/models/" + g.Model + ":streamGenerateContent?alt=sse"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewBuffer(payload))
	if err != nil {
		return nil, fmt.Errorf("gemini: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	// 密钥任走请求头，不放进url中，避免日志
	httpReq.Header.Set("x-goog-api-key", g.APIKey)
	resp, err := g.HTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("gemini: do request: %w", err)
	}
	// 非 2xx时响应的不是时间流，需读出后作为错误信息并关闭
	// 不能交给SSE解析器，否则会把错误JSON当成事件
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("gemini: api status %d: %s", resp.StatusCode, provider.Truncate(data, 512))
	}

	return &geminiStream{
		reader: provider.NewSSEReader(resp.Body),
		body:   resp.Body,
	}, nil
}

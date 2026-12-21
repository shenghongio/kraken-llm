package provider

import (
	"context"
	"unicode/utf8"
)

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

type Message struct {
	Role    Role
	Content string
}
type Request struct {
	Messages          []Message
	MaxTokens         int
	Temperature       float64
	TopP              float64 // 核采样，0 表示未设置（配合 omitempty 省略）
	TopK              int     // 仅 Gemini，OpenAI 忽略
	SystemInstruction string
	// Params 是 Provider 级参数（如 reasoning_effort / thinking / service_tier），
	// 由各 Provider 认识并映射到自家 API body；不认识的键报错或忽略。
	Params map[string]string
}
type Usage struct {
	InputTokens  int
	OutputTokens int
	TotalTokens  int
}
type Response struct {
	Text  string
	Usage Usage
	// FinishReason 是上游给出的结束原因原文，各协议取值不同。
	// 空字符串表示上游未提供。调用方不应依赖具体取值，
	// 只在需要提示"回复是否被截断"时自行判断。
	FinishReason string
}
type Provider interface {
	Generate(ctx context.Context, req *Request) (*Response, error)
}

// Truncate 把错误响应体截断到至多 n 个字节，超出部分以 "..." 代替。
// n 非正数时不保留任何内容，避免 b[:n] 触发切片越界 panic。
// 截断点会回退到 UTF-8 字符边界，防止把一个多字节字符切成乱码。
func Truncate(b []byte, n int) string {
	if n <= 0 {
		if len(b) == 0 {
			return ""
		}
		return "..."
	}
	if len(b) <= n {
		return string(b)
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(b[cut]) {
		cut--
	}
	return string(b[:cut]) + "..."
}

// StreamEvent 是流式响应中的一个增量时间，一次Recv可能只带文本，也可能只带结束原因，用量，三者可任意组合
type StreamEvent struct {
	// Text 新增文本，可能为空，
	Text string
	// FinishReason 仅在流结束的那一段携带，取值由上游协议决定
	FinishReason string
	// Usage 仅在流末尾携带，nil 表示本段不携带用量
	Usage *Usage
}

// Stream 是一次流式底化的读取端，反复调用Recv 直到它返回io.EOF 随后必须调用Close 释放资源.Recv 返回非io.EOF 的错误时，流已不可继续读取，调用方仍调用Close
type Stream interface {
	Recv() (*StreamEvent, error)
	Close() error
}

// StreamingProvider 额外支持流式输出的Provider，独立于Provider：未实现流式的Provider。
// 不必为满足接口而填充空方法，调用方用类型断言探测
type StreamingProvider interface {
	Provider
	OpenStream(ctx context.Context, req *Request) (Stream, error)
}

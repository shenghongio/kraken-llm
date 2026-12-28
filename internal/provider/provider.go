package provider

import (
	"context"
	"encoding/json"
	"unicode/utf8"
)

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	// 新增 function call 需要两种新角色：
	//   - RoleSystem：系统指令以消息形式出现（多轮对话首条显式表达）。
	//   - RoleTool：工具执行结果，function call 第二轮用 tool 角色回填结果。
	// 现有 Request.SystemInstruction 顶层字段保持不变，两者并存互不影响
	RoleSystem Role = "system"
	RoleTool   Role = "tool"
)

type Message struct {
	Role    Role   `json:"role"`
	Content string `json:"content"`
	// ToolCalls 仅 assistant 消息需要：第二轮请求时，要把模型上一轮发起的
	// 工具调用原样带回，供上游把 assistant 与后续 tool 结果关联起来。
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	// ToolCallID 仅 tool 消息需要：工具执行结果回填时，用它对应到
	// 上游生成的那次 ToolCall.ID。
	ToolCallID string `json:"tool_call_id,omitempty"`
}

// Tool 是可供模型调用的工具声明，Provider 只负责把它翻译成
// 自家协议（OpenAI 的 tool 数组 / Gemini 的 functionDeclarations），
// 不感知工具如何执行——执行由 Tool Registry 层负责（§Provider/Tool 解耦）。
type Tool struct {
	Type     string       `json:"type"` // 目前固定为 "function"
	Function ToolFunction `json:"function"`
}

// ToolFunction 是工具的函数描述。Parameters 是 JSON Schema（原样透传），
// 供上游做参数校验，也供 Tool Registry 在本地做参数校验。
type ToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type Request struct {
	Messages          []Message
	MaxTokens         int
	Temperature       float64
	TopP              float64 // 核采样，0 表示未设置（配合 omitempty 省略）
	TopK              int     // 仅 Gemini，OpenAI 忽略
	SystemInstruction string
	// Tools 是本次请求要声明的可用工具。空表示纯文本对话，不启用 function call。
	Tools []Tool
	// Params 是 Provider 级参数（如 reasoning_effort / thinking / service_tier），
	// 由各 Provider 认识并映射到自家 API body；不认识的键报错或忽略。
	Params map[string]string
}
type Usage struct {
	InputTokens  int
	OutputTokens int
	TotalTokens  int
}

// FunctionCall 是工具调用里的 function 字段。
// Name 是工具名称，Arguments 是 JSON 编码的参数字符串（各家协议均约定为字符串），
// 调用方拿到后再自行 json.Unmarshal 成具体参数结构。
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolCall 是模型发起的一次工具调用声明。
// ID 由上游生成，第二轮用 tool 角色回填结果时靠它建立对应关系。
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"` // 目前固定为 "function"
	Function FunctionCall `json:"function"`
}

type Response struct {
	Text  string
	Usage Usage
	// FinishReason 是上游给出的结束原因原文，各协议取值不同。
	// 空字符串表示上游未提供。调用方不应依赖具体取值，
	// 只在需要提示"回复是否被截断"时自行判断。
	FinishReason string
	// ToolCalls 是模型请求的工具调用列表，非 function call 场景为空。
	// 各 Provider 负责把自家协议的 tool_calls 统一映射到这个结构，
	// 调用方（Application 层）据此决定是否执行工具并继续对话
	ToolCalls []ToolCall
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

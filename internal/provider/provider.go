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
	SystemInstruction string
}
type Usage struct {
	InputTokens  int
	OutputTokens int
	TotalTokens  int
}
type Response struct {
	Text  string
	Usage Usage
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

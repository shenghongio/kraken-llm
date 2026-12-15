package provider

import "context"

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleSystem    Role = "system"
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

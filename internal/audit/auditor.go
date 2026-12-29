package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/shenghongio/kraken-llm/internal/provider"
)

// 输入大小与输出长度默认值。单个需求文件与 skill 文件总量分别受限，
// 超限直接报错、绝不静默截断；本阶段暂不提供 CLI 动态调整入口。
const (
	// DefaultMaxInputBytes 是单个需求文件默认大小上限（200KB）。
	DefaultMaxInputBytes = 200 * 1024
	// DefaultMaxSkillBytes 是 skill 参与审计的文件内容总量上限（1MB），
	// 独立于需求文件限制，避免大量引用文件造成上下文膨胀。
	DefaultMaxSkillBytes = 1024 * 1024
	// DefaultMaxTokens 是审计报告默认最大输出 token 数。
	// 独立于聊天默认值，因为结构化审计报告需要更大的输出空间；
	// 深度思考模型（如 kimi-k3 系列）的 reasoning 与正文共享该预算，
	// reasoning 波动会挤占正文空间，因此需要比聊天更大的余量。
	DefaultMaxTokens = 16384
)

// Options 是 LLMAuditor 的可配置项，零值会回退到默认值。
//
// Params 是预留的软提示扩展点：当 provider 支持结构化输出能力时，
// 可通过它注入 response_format 等参数；provider 不支持时保持为空，
// 此时依赖 Prompt 中的 JSON 约束。无论是否注入，产出都必须经过
// Go 侧结构与语义校验。
type Options struct {
	SystemPrompt  string
	MaxTokens     int
	MaxInputBytes int
	MaxSkillBytes int
	Params        map[string]string
}

// withDefaults 用默认值填充零值字段，返回规范化后的 Options。
func (o Options) withDefaults() Options {
	if o.SystemPrompt == "" {
		o.SystemPrompt = systemPrompt
	}
	if o.MaxTokens <= 0 {
		o.MaxTokens = DefaultMaxTokens
	}
	if o.MaxInputBytes <= 0 {
		o.MaxInputBytes = DefaultMaxInputBytes
	}
	if o.MaxSkillBytes <= 0 {
		o.MaxSkillBytes = DefaultMaxSkillBytes
	}
	return o
}

// LLMAuditor 通过现有 provider.Provider 抽象执行需求审计。
// 它不依赖任何具体厂商，也不新建模型调用框架。
type LLMAuditor struct {
	client provider.Provider
	opts   Options
}

// NewLLMAuditor 构造一个审计器。client 不能为 nil。
func NewLLMAuditor(client provider.Provider, opts Options) *LLMAuditor {
	return &LLMAuditor{client: client, opts: opts.withDefaults()}
}

// Audit 执行一次完整审计，返回经过 Go 侧校验与归一化的报告。
//
// 失败（模型调用失败、输出解析失败、结构校验失败）统一返回 error，
// 由调用方决定退出码（CLI 层映射为 3）。
func (a *LLMAuditor) Audit(ctx context.Context, input AuditContext) (*AuditReport, error) {
	if a.client == nil {
		return nil, fmt.Errorf("audit: nil provider")
	}
	if err := a.checkInputSize(input); err != nil {
		return nil, err
	}

	resp, err := a.client.Generate(ctx, &provider.Request{
		Messages:          []provider.Message{{Role: provider.RoleUser, Content: buildUserMessage(input)}},
		SystemInstruction: a.opts.SystemPrompt,
		MaxTokens:         a.opts.MaxTokens,
		Temperature:       0,
		Params:            a.opts.Params,
	})
	if err != nil {
		return nil, fmt.Errorf("audit: model call: %w", err)
	}
	// 输出因达到长度上限而被截断时 JSON 必然不完整，提前给出明确错误，
	// 而不是让 parseReport 抛出含糊的 "unexpected end of JSON input"。
	if outputTruncated(resp.FinishReason) {
		return nil, fmt.Errorf("audit: model output truncated (finish_reason=%s)", resp.FinishReason)
	}

	rep, err := parseReport(resp.Text)
	if err != nil {
		return nil, err
	}
	if err := Validate(rep, input.Files); err != nil {
		return nil, fmt.Errorf("audit: invalid report: %w", err)
	}
	normalizeReport(rep, input)
	return rep, nil
}

// checkInputSize 校验需求文件与 skill 文件总量，超限直接报错、不截断。
func (a *LLMAuditor) checkInputSize(input AuditContext) error {
	if len(input.Requirements) > a.opts.MaxInputBytes {
		return fmt.Errorf("audit: requirement document exceeds %d bytes", a.opts.MaxInputBytes)
	}
	var total int
	for _, f := range input.Files {
		total += len(f.Content)
	}
	if total > a.opts.MaxSkillBytes {
		return fmt.Errorf("audit: skill files total %d bytes exceeds %d bytes", total, a.opts.MaxSkillBytes)
	}
	return nil
}

// parseReport 从模型文本中提取并解析 JSON 报告。
//
// 输出解析不信任模型的“JSON 纯净性”：先剥离可能的 markdown 代码块，
// 再做严格 JSON 反序列化，任何解析失败都视为审计执行失败。
func parseReport(text string) (*AuditReport, error) {
	text = extractJSON(text)
	if text == "" {
		return nil, fmt.Errorf("audit: parse report: empty model output")
	}
	var rep AuditReport
	if err := json.Unmarshal([]byte(text), &rep); err != nil {
		return nil, fmt.Errorf("audit: parse report: %w (%d chars)", err, len(text))
	}
	return &rep, nil
}

// outputTruncated 判断结束原因是否表示输出因达到长度上限而被截断。
// 空值视为上游未提供、不做判断；length / max_tokens 是常见的截断标记，
// 此时模型在写完 JSON 前就被切断，产出必然不完整。
func outputTruncated(finish string) bool {
	if finish == "" {
		return false
	}
	switch strings.ToLower(finish) {
	case "length", "max_tokens":
		return true
	}
	return false
}

// extractJSON 去掉模型可能包裹的 ```json ... ``` 代码块与首尾空白。
func extractJSON(text string) string {
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, "```") {
		// 去掉 ```json 或 ``` 首行，以及结尾 ```。
		if nl := strings.IndexByte(t, '\n'); nl >= 0 {
			t = t[nl+1:]
		}
		if idx := strings.LastIndex(t, "```"); idx >= 0 {
			t = t[:idx]
		}
	}
	return strings.TrimSpace(t)
}

// normalizeReport 用 Go 侧权威信息覆盖模型可能填错的字段：
// skill_name 以输入为准，summary 由 findings 重新计算，绝不信任模型计数。
func normalizeReport(rep *AuditReport, input AuditContext) {
	rep.SkillName = input.Skill.Name
	recomputeSummary(rep)
}

// recomputeSummary 根据 findings 的实际状态重新统计汇总。
func recomputeSummary(rep *AuditReport) {
	s := AuditSummary{Total: len(rep.Findings)}
	for _, f := range rep.Findings {
		switch Status(f.Status) {
		case StatusCovered:
			s.Covered++
		case StatusPartial:
			s.Partial++
		case StatusMissing:
			s.Missing++
		case StatusConflict:
			s.Conflict++
		case StatusUnknown:
			s.Unknown++
		}
	}
	rep.Summary = s
}

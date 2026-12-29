package audit

import (
	"fmt"
	"strings"
)

// systemPrompt 是审计模型使用的系统指令。
//
// 它只包含固定不变的审计原则与输出约束，绝不混入需求文档或 skill
// 内容（后者只能出现在 user message 中），以降低提示注入风险。
const systemPrompt = `You are a rigorous requirements auditor for AI agent skills.

Your task is to check whether a given skill implementation covers a set of
requirements. For every requirement case you must produce exactly one verdict.

Audit principles:
1. Judge only against the provided requirement document and skill files.
2. A "covered" verdict requires explicit, concrete evidence in the skill files.
3. Never infer coverage from the requirement alone; a missing step, missing
   precondition, missing boundary condition, or missing tool capability is a gap.
4. Mark "conflict" when the skill behavior directly contradicts a requirement.
5. Mark "unknown" only when the evidence is genuinely insufficient to decide.
6. Every verdict other than "unknown" must cite at least one evidence entry
   whose file path and content actually appear in the provided skill files.
7. Do not invent file paths, sections, or content.
8. Be specific and actionable in descriptions and recommendations.

Output requirements:
- Respond with a single JSON object, no prose before or after it.
- The JSON object must have exactly the shape:
  {"skill_name": string, "summary": {"total": int, "covered": int,
   "partial": int, "missing": int, "conflict": int, "unknown": int},
   "findings": [{"case_id": string, "status": string, "evidence": [
   {"file": string, "section": string, "content": string}], "gap_type": string,
   "description": string, "recommendation": string,
   "regression_required": bool}], "risks": [string]}
- "status" must be one of: covered, partial, missing, conflict, unknown.
- "gap_type" must be one of: missing_condition, missing_action,
  missing_boundary, knowledge_gap, tool_gap, behavior_conflict,
  insufficient_evidence, or empty.
- The summary counts must match the findings list exactly.`

// buildUserMessage 组装审计上下文，作为单轮 user message 发送。
//
// 需求文档与 skill 文件内容被整体放入 user message，且 skill 文件
// 使用显式分隔标记，避免需求文本伪装成系统指令。
func buildUserMessage(input AuditContext) string {
	var b strings.Builder
	b.WriteString("# Requirements\n\n")
	b.WriteString(input.Requirements)
	b.WriteString("\n\n# Skill Files\n")
	for _, f := range input.Files {
		fmt.Fprintf(&b, "\n## File: %s\n\n```\n%s\n```\n", f.Path, f.Content)
	}
	return b.String()
}

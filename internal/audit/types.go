// Package audit 实现基于 LLM 的 Skill 需求审计。
//
// 审计的确定性边界：Prompt 与报告 Schema 是确定性的；模型只负责
// “对照需求判断每个用例是否被 skill 覆盖”，其产出必须经过 Go 侧
// 结构校验与语义校验，绝不把模型的结构化输出能力当作正确性保障。
package audit

import (
	"github.com/shenghongio/kraken-llm/internal/skill"
)

// Status 是单个审计用例的覆盖判定结果，共五态。
type Status string

const (
	StatusCovered  Status = "covered"  // 完全覆盖
	StatusPartial  Status = "partial"  // 部分覆盖（存在缺口）
	StatusMissing  Status = "missing"  // 完全缺失
	StatusConflict Status = "conflict" // 行为冲突（skill 与需求矛盾）
	StatusUnknown  Status = "unknown"  // 证据不足，无法判定
)

// validStatus 判断 s 是否为合法的覆盖判定结果。
func validStatus(s string) bool {
	switch Status(s) {
	case StatusCovered, StatusPartial, StatusMissing, StatusConflict, StatusUnknown:
		return true
	}
	return false
}

// GapType 是缺口类型，仅当 Status 为 partial/missing/conflict 时有意义。
type GapType string

const (
	GapMissingCondition     GapType = "missing_condition"     // 缺失前置条件
	GapMissingAction        GapType = "missing_action"        // 缺失动作步骤
	GapMissingBoundary      GapType = "missing_boundary"      // 缺失边界与异常处理
	GapKnowledgeGap         GapType = "knowledge_gap"         // 缺失领域知识
	GapToolGap              GapType = "tool_gap"              // 缺失工具能力
	GapBehaviorConflict     GapType = "behavior_conflict"     // 行为冲突
	GapInsufficientEvidence GapType = "insufficient_evidence" // 证据不足
)

// validGapType 判断 g 是否为合法缺口类型（空串视为合法，表示未标注）。
func validGapType(g string) bool {
	if g == "" {
		return true
	}
	switch GapType(g) {
	case GapMissingCondition, GapMissingAction, GapMissingBoundary,
		GapKnowledgeGap, GapToolGap, GapBehaviorConflict, GapInsufficientEvidence:
		return true
	}
	return false
}

// SkillFile 复用 skill 包的文件内容定义，避免重复类型。
type SkillFile = skill.FileContent

// AuditBaseline 描述审计所依据的基线（可选，用于来源追踪）。
type AuditBaseline struct {
	Source string `json:"source,omitempty"`
	Commit string `json:"commit,omitempty"`
}

// AuditContext 是一次审计的完整输入：skill、skill 文件、需求文档、基线。
type AuditContext struct {
	Skill        skill.Skill
	Files        []SkillFile
	Requirements string
	Baseline     AuditBaseline
}

// AuditReport 是审计产出的最终报告。
type AuditReport struct {
	SkillName string       `json:"skill_name"`
	Summary   AuditSummary `json:"summary"`
	Findings  []Finding    `json:"findings"`
	Risks     []string     `json:"risks,omitempty"`
}

// AuditSummary 汇总各覆盖判定结果的数量。
type AuditSummary struct {
	Total    int `json:"total"`
	Covered  int `json:"covered"`
	Partial  int `json:"partial"`
	Missing  int `json:"missing"`
	Conflict int `json:"conflict"`
	Unknown  int `json:"unknown"`
}

// Finding 是单个审计用例的判定结果。
type Finding struct {
	CaseID             string     `json:"case_id"`
	Status             string     `json:"status"`
	Evidence           []Evidence `json:"evidence"`
	GapType            string     `json:"gap_type,omitempty"`
	Description        string     `json:"description"`
	Recommendation     string     `json:"recommendation,omitempty"`
	RegressionRequired bool       `json:"regression_required"`
}

// Evidence 是支撑单个判定的证据引用，必须能定位到真实文件。
type Evidence struct {
	File    string `json:"file"`
	Section string `json:"section,omitempty"`
	Content string `json:"content"`
}

// IsBlocking 判断审计报告的总体结论是否为阻塞问题。
//
// 仅 missing/conflict 为阻塞（对应 CLI 退出码 1）；partial/unknown
// 不阻塞。退出码 0 仅表示未发现阻塞问题，不代表审计完全通过。
func (r *AuditReport) IsBlocking() bool {
	return r.Summary.Missing > 0 || r.Summary.Conflict > 0
}

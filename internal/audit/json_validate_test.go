package audit

import (
	"testing"
)

// 本文件是 JSON 结构校验测试：直接测报告 JSON 的提取、解析、结构/语义
// 校验与 summary 重算，不依赖 mockProvider，也不走完整审计流程。

func testFiles() []SkillFile {
	return []SkillFile{
		{Path: "SKILL.md", Content: "body"},
		{Path: "refs/a.md", Content: "a"},
	}
}

// --- JSON 提取 ---

func TestExtractJSON(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`{"a":1}`, `{"a":1}`},
		{"```json\n{\"a\":1}\n```", `{"a":1}`},
		{"```\n{\"a\":1}\n```", `{"a":1}`},
		{"  \n{\"a\":1}\n  ", `{"a":1}`},
	}
	for _, c := range cases {
		if got := extractJSON(c.in); got != c.want {
			t.Errorf("extractJSON(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// --- 枚举校验 ---

func TestValidStatus(t *testing.T) {
	for _, s := range []string{"covered", "partial", "missing", "conflict", "unknown"} {
		if !validStatus(s) {
			t.Errorf("validStatus(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "Covered", "covered ", "foo", "yes"} {
		if validStatus(s) {
			t.Errorf("validStatus(%q) = true, want false", s)
		}
	}
}

func TestValidGapType(t *testing.T) {
	for _, g := range []string{"", "missing_condition", "missing_action", "missing_boundary",
		"knowledge_gap", "tool_gap", "behavior_conflict", "insufficient_evidence"} {
		if !validGapType(g) {
			t.Errorf("validGapType(%q) = false, want true", g)
		}
	}
	if validGapType("nope") {
		t.Error("validGapType(nope) = true, want false")
	}
}

// --- 报告结构校验 ---

func TestValidateOK(t *testing.T) {
	rep := &AuditReport{
		Findings: []Finding{
			{CaseID: "R1", Status: "covered", Evidence: []Evidence{{File: "SKILL.md"}}},
			{CaseID: "R2", Status: "partial", GapType: "missing_action", Evidence: []Evidence{{File: "refs/a.md"}}},
			{CaseID: "R3", Status: "unknown"},
		},
	}
	if err := Validate(rep, testFiles()); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestValidateNilReport(t *testing.T) {
	if err := Validate(nil, testFiles()); err == nil {
		t.Fatal("expected nil report error")
	}
}

func TestValidateMissingEvidence(t *testing.T) {
	rep := &AuditReport{
		Findings: []Finding{{CaseID: "R1", Status: "covered"}},
	}
	if err := Validate(rep, testFiles()); err == nil {
		t.Fatal("expected missing evidence error for covered")
	}
}

func TestValidateEvidenceFileNotFound(t *testing.T) {
	rep := &AuditReport{
		Findings: []Finding{
			{CaseID: "R1", Status: "covered", Evidence: []Evidence{{File: "ghost.md"}}},
		},
	}
	if err := Validate(rep, testFiles()); err == nil {
		t.Fatal("expected evidence file error")
	}
}

func TestValidateUnknownNeedsNoEvidence(t *testing.T) {
	rep := &AuditReport{
		Findings: []Finding{{CaseID: "R1", Status: "unknown", GapType: "insufficient_evidence"}},
	}
	if err := Validate(rep, testFiles()); err != nil {
		t.Errorf("unknown finding must not require evidence: %v", err)
	}
}

// --- 报告解析与语义校验 ---

func TestParseReportInvalidJSON(t *testing.T) {
	if _, err := parseReport("this is not json"); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestParseReportInvalidStatus(t *testing.T) {
	body := `{"skill_name":"demo","summary":{"total":1,"covered":1},"findings":[{"case_id":"R1","status":"wrong","evidence":[{"file":"SKILL.md","content":"body"}],"description":"x"}]}`
	rep, err := parseReport(body)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if err := Validate(rep, testFiles()); err == nil {
		t.Fatal("expected invalid status error")
	}
}

func TestParseReportEmptyCaseID(t *testing.T) {
	body := `{"skill_name":"demo","summary":{"total":1,"covered":1},"findings":[{"case_id":"","status":"covered","evidence":[{"file":"SKILL.md","content":"body"}],"description":"x"}]}`
	rep, err := parseReport(body)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if err := Validate(rep, testFiles()); err == nil {
		t.Fatal("expected empty case_id error")
	}
}

func TestParseReportEvidenceNotInSkill(t *testing.T) {
	body := `{"skill_name":"demo","summary":{"total":1,"covered":1},"findings":[{"case_id":"R1","status":"covered","evidence":[{"file":"nope.md","content":"x"}],"description":"x"}]}`
	rep, err := parseReport(body)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if err := Validate(rep, testFiles()); err == nil {
		t.Fatal("expected evidence file error")
	}
}

// --- summary 重算 ---

func TestRecomputeSummary(t *testing.T) {
	rep := &AuditReport{
		Findings: []Finding{
			{Status: "covered"},
			{Status: "covered"},
			{Status: "partial"},
			{Status: "missing"},
			{Status: "conflict"},
			{Status: "unknown"},
			{Status: "unknown"},
		},
	}
	recomputeSummary(rep)
	want := AuditSummary{Total: 7, Covered: 2, Partial: 1, Missing: 1, Conflict: 1, Unknown: 2}
	if rep.Summary != want {
		t.Errorf("summary = %+v, want %+v", rep.Summary, want)
	}
}

// TestNormalizeReportRecomputesSummary 验证模型谎报的 skill_name 与计数会被 Go 侧权威信息覆盖。
func TestNormalizeReportRecomputesSummary(t *testing.T) {
	rep := &AuditReport{
		SkillName: "wrong",
		Summary:   AuditSummary{Total: 10, Covered: 10},
		Findings:  []Finding{{CaseID: "R1", Status: "covered", Evidence: []Evidence{{File: "SKILL.md"}}}},
	}
	normalizeReport(rep, testContext())

	if rep.SkillName != "demo" {
		t.Errorf("skill_name = %q, want demo", rep.SkillName)
	}
	if rep.Summary.Total != 1 || rep.Summary.Covered != 1 {
		t.Errorf("summary not recomputed: %+v", rep.Summary)
	}
}

// --- 阻塞语义 ---

func TestIsBlocking(t *testing.T) {
	cases := []struct {
		summary AuditSummary
		want    bool
	}{
		{AuditSummary{Missing: 1}, true},
		{AuditSummary{Conflict: 1}, true},
		{AuditSummary{Missing: 0, Conflict: 1}, true},
		{AuditSummary{Partial: 1}, false},
		{AuditSummary{Unknown: 1}, false},
		{AuditSummary{Covered: 3}, false},
		{AuditSummary{}, false},
	}
	for _, c := range cases {
		r := &AuditReport{Summary: c.summary}
		if got := r.IsBlocking(); got != c.want {
			t.Errorf("IsBlocking(%+v) = %v, want %v", c.summary, got, c.want)
		}
	}
}

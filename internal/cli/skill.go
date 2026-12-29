package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/shenghongio/kraken-llm/internal/audit"
	"github.com/shenghongio/kraken-llm/internal/skill"
)

// defaultSkillDir 返回默认技能目录 ~/.kraken/skills。
// 取不到用户目录时回落到当前目录 .kraken/skills，避免直接失败（与 chat 的 sessions 一致）。
func defaultSkillDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".kraken", "skills")
	}
	return filepath.Join(home, ".kraken", "skills")
}

// normDir 把目录规范化为绝对路径形式，用于比较与统一显示。
func normDir(d string) string {
	if a, err := filepath.Abs(d); err == nil {
		return filepath.Clean(a)
	}
	return filepath.Clean(d)
}

// printReport 把 inspect 报告打印到 w，字段对齐、结构可读。
func printReport(w io.Writer, rep *skill.Report) {
	fmt.Fprintf(w, "name:        %s\n", rep.Name)
	fmt.Fprintf(w, "directory:   %s\n", normDir(rep.Directory))
	fmt.Fprintf(w, "entry:       %s\n", normDir(rep.Entry))
	fmt.Fprintf(w, "description: %s\n", rep.Description)

	fmt.Fprintf(w, "\nfiles (%d):\n", len(rep.Files))
	for _, f := range rep.Files {
		fmt.Fprintf(w, "  %s\n", f)
	}
	fmt.Fprintf(w, "\nreferences (%d):\n", len(rep.References))
	for _, r := range rep.References {
		fmt.Fprintf(w, "  %s\n", r)
	}
	fmt.Fprintf(w, "\nscripts (%d):\n", len(rep.Scripts))
	for _, s := range rep.Scripts {
		fmt.Fprintf(w, "  %s\n", s)
	}
	if len(rep.Missing) > 0 {
		fmt.Fprintf(w, "\nmissing (%d):\n", len(rep.Missing))
		for _, m := range rep.Missing {
			fmt.Fprintf(w, "  %s\n", m)
		}
	}

	status := "ok"
	if !rep.Validation.Valid {
		status = "failed"
	}
	fmt.Fprintf(w, "\nvalidation: %s\n", status)
	printIssues(w, rep.Validation.Issues)
}

// printLint 打印 lint 的通过状态与分级发现。
func printLint(w io.Writer, name string, res *skill.ValidationResult) {
	if res.Valid {
		fmt.Fprintf(w, "ok: %s\n", name)
	} else {
		fmt.Fprintf(w, "fail: %s\n", name)
	}
	printIssues(w, res.Issues)
}

// printIssues 逐条打印校验发现，path 为空时省略位置。
func printIssues(w io.Writer, issues []skill.Issue) {
	for _, iss := range issues {
		if iss.Path != "" {
			fmt.Fprintf(w, "  [%s] %s %s: %s\n", iss.Severity, iss.Rule, iss.Path, iss.Message)
		} else {
			fmt.Fprintf(w, "  [%s] %s: %s\n", iss.Severity, iss.Rule, iss.Message)
		}
	}
}

// isGitURL 判断来源是否像 Git 仓库地址，用于区分「本地目录」与「Git 安装」。
func isGitURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") ||
		strings.HasPrefix(s, "git@") || strings.HasPrefix(s, "ssh://") ||
		strings.HasPrefix(s, "git://") || strings.HasPrefix(s, "file://")
}

// readRequirement 读取需求文档。先 stat 检查大小再读，超限直接报错，
// 避免把超大文件整块读入内存。
func readRequirement(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("read requirement: %w", err)
	}
	if info.Size() > audit.DefaultMaxInputBytes {
		return nil, fmt.Errorf("requirement document exceeds %d bytes", audit.DefaultMaxInputBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read requirement: %w", err)
	}
	return data, nil
}

// emitAuditReport 按格式渲染报告：默认写 stdout，指定 --output 时写文件。
func emitAuditReport(w io.Writer, rep *audit.AuditReport, format, outputPath string) error {
	var buf bytes.Buffer
	if format == "json" {
		enc := json.NewEncoder(&buf)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			return fmt.Errorf("encode report: %w", err)
		}
	} else {
		printAuditMarkdown(&buf, rep)
	}

	if outputPath == "" {
		_, err := io.Copy(w, &buf)
		return err
	}
	if err := os.WriteFile(outputPath, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	fmt.Fprintf(w, "report written to %s\n", outputPath)
	return nil
}

// printAuditMarkdown 把审计报告渲染为可读的 markdown 文本。
func printAuditMarkdown(w io.Writer, rep *audit.AuditReport) {
	fmt.Fprintf(w, "skill: %s\n", rep.SkillName)
	fmt.Fprintf(w, "summary:\n")
	fmt.Fprintf(w, "  total:    %d\n", rep.Summary.Total)
	fmt.Fprintf(w, "  covered:  %d\n", rep.Summary.Covered)
	fmt.Fprintf(w, "  partial:  %d\n", rep.Summary.Partial)
	fmt.Fprintf(w, "  missing:  %d\n", rep.Summary.Missing)
	fmt.Fprintf(w, "  conflict: %d\n", rep.Summary.Conflict)
	fmt.Fprintf(w, "  unknown:  %d\n", rep.Summary.Unknown)

	for _, f := range rep.Findings {
		fmt.Fprintf(w, "\n[%s] %s\n", f.Status, f.CaseID)
		if f.GapType != "" {
			fmt.Fprintf(w, "  gap_type: %s\n", f.GapType)
		}
		if f.Description != "" {
			fmt.Fprintf(w, "  description: %s\n", f.Description)
		}
		if f.Recommendation != "" {
			fmt.Fprintf(w, "  recommendation: %s\n", f.Recommendation)
		}
		if f.RegressionRequired {
			fmt.Fprintf(w, "  regression_required: true\n")
		}
		for _, ev := range f.Evidence {
			if ev.Section != "" {
				fmt.Fprintf(w, "  evidence: %s (%s): %s\n", ev.File, ev.Section, ev.Content)
			} else {
				fmt.Fprintf(w, "  evidence: %s: %s\n", ev.File, ev.Content)
			}
		}
	}
	if len(rep.Risks) > 0 {
		fmt.Fprintf(w, "\nrisks:\n")
		for _, r := range rep.Risks {
			fmt.Fprintf(w, "  - %s\n", r)
		}
	}
}

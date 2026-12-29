package audit

import (
	"errors"
	"fmt"
	"strings"
)

// Validate 对模型产出的报告做 Go 侧结构与语义校验。
//
// 这是审计正确性的最后一道防线，与 provider 是否支持结构化输出无关：
//   - case_id 不能为空；
//   - status 必须是五态之一；
//   - gap_type 必须是合法缺口类型（或空）；
//   - 除 unknown 外的判定必须给出证据；
//   - 证据引用的文件必须真实存在于 skill 文件清单中，杜绝模型编造路径。
//
// summary 的一致性不在此校验（由 recomputeSummary 在归一化时重算），
// 因此模型填错计数不会污染最终报告。
func Validate(rep *AuditReport, files []SkillFile) error {
	if rep == nil {
		return errors.New("audit: nil report")
	}
	fileSet := make(map[string]bool, len(files))
	for _, f := range files {
		fileSet[f.Path] = true
	}

	for i, f := range rep.Findings {
		if strings.TrimSpace(f.CaseID) == "" {
			return fmt.Errorf("audit: finding %d: empty case_id", i)
		}
		if !validStatus(f.Status) {
			return fmt.Errorf("audit: finding %d: invalid status %q", i, f.Status)
		}
		if !validGapType(f.GapType) {
			return fmt.Errorf("audit: finding %d: invalid gap_type %q", i, f.GapType)
		}
		if Status(f.Status) == StatusUnknown {
			continue
		}
		if len(f.Evidence) == 0 {
			return fmt.Errorf("audit: finding %d: status %q requires evidence", i, f.Status)
		}
		for _, ev := range f.Evidence {
			if !fileSet[ev.File] {
				return fmt.Errorf("audit: finding %d: evidence file %q not found in skill", i, ev.File)
			}
		}
	}
	return nil
}

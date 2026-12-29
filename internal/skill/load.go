package skill

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// FileContent 是 skill 目录内一个被读取文件的相对路径与原文。
// 相对路径使用斜杠分隔（与 inspect 报告的 Files 一致），便于跨平台比较。
type FileContent struct {
	Path    string
	Content string
}

// LoadFiles 安全读取 root 下名为 name 的 skill 的全部文件内容。
//
// 复用 loadForCheck 完成目录定位（含缺失/损坏 SKILL.md 的定位），
// 复用 listFiles 得到文件清单（已跳过 .git）。读取阶段额外做到：
//   - 不跟随符号链接（Lstat 识别后跳过）；
//   - 所有读取被限制在 skill 目录内，不访问目录外文件；
//   - 不执行任何脚本或命令。
//
// skill 无法解析（缺失或损坏的 SKILL.md）时返回错误，因为审计需要有效内容。
func LoadFiles(root, name string) (Skill, []FileContent, error) {
	ld, _, err := loadForCheck(root, name)
	if err != nil {
		return Skill{}, nil, err
	}
	if ld.sk.Name == "" {
		return Skill{}, nil, fmt.Errorf("skill: %s: no valid SKILL.md", name)
	}

	files := make([]FileContent, 0, len(ld.files))
	for _, rel := range ld.files {
		p := filepath.Join(ld.dir, filepath.FromSlash(rel))
		info, err := os.Lstat(p)
		if err != nil {
			return Skill{}, nil, fmt.Errorf("skill: stat %s: %w", rel, err)
		}
		// 符号链接可能是目录穿越的入口，一律跳过，不跟随。
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		content, err := os.ReadFile(p)
		if err != nil {
			return Skill{}, nil, fmt.Errorf("skill: read %s: %w", rel, err)
		}
		files = append(files, FileContent{Path: rel, Content: string(content)})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return ld.sk, files, nil
}

// Package skill 负责 Skill 的解析、目录扫描与注册。
//
// Skill 是可复用的工作流程说明和领域知识载体，入口文件是 SKILL.md：
// 以 YAML frontmatter 声明 name 与 description，正文是 Markdown 指引。
// 本包只解析与注册，不执行 Skill 中的任何脚本或命令（见 AGENTS.md §9 安全边界）。
package skill

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/shenghongio/kraken-llm/internal/provider"
	"github.com/shenghongio/kraken-llm/internal/tool"
)

// Skill 是一个已解析的技能声明。
type Skill struct {
	Name        string // 唯一名，仅字母/数字/-/_，也是注册进工具表的名字
	Description string // 一句话描述，作为工具 description 供模型发现
	Body        string // SKILL.md 正文（frontmatter 之后的 Markdown 指引）
}

// Parse 解析 SKILL.md 的完整内容。
// 内容必须以 YAML frontmatter 开头（用单独成行的 --- 包裹），
// frontmatter 必须含 name 与 description，其余部分作为正文。
func Parse(content string) (Skill, error) {
	content = strings.TrimPrefix(content, "\ufeff") // 去 BOM
	fm, body, err := splitFrontmatter(content)
	if err != nil {
		return Skill{}, err
	}
	var meta struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if err := yaml.Unmarshal([]byte(fm), &meta); err != nil {
		return Skill{}, fmt.Errorf("skill: parse frontmatter: %w", err)
	}
	if meta.Name == "" {
		return Skill{}, errors.New("skill: frontmatter missing name")
	}
	if !validName(meta.Name) {
		return Skill{}, fmt.Errorf("skill: invalid name %q: only letters, digits, '-' and '_' allowed", meta.Name)
	}
	if meta.Description == "" {
		return Skill{}, fmt.Errorf("skill %s: frontmatter missing description", meta.Name)
	}
	return Skill{Name: meta.Name, Description: meta.Description, Body: body}, nil
}

// splitFrontmatter 把内容拆成 frontmatter 与正文。
// frontmatter 必须以单独成行的 --- 开始并结束。
func splitFrontmatter(content string) (string, string, error) {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", "", errors.New("skill: missing frontmatter (must start with ---)")
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			fm := strings.Join(lines[1:i], "\n")
			body := strings.Join(lines[i+1:], "\n")
			return fm, strings.TrimLeft(body, "\r\n"), nil
		}
	}
	return "", "", errors.New("skill: unterminated frontmatter (missing closing ---)")
}

// validName 校验 Skill 名只含字母/数字/-/_，防止作为工具名或路径时出问题。
func validName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// LoadDir 扫描 dir 下所有子目录，读取各自的 SKILL.md 并解析。
// 没有 SKILL.md 的子目录被跳过；任一 SKILL.md 解析失败则整体报错，
// 避免把半套技能静默注册进去。结果按目录名排序，保证稳定。
func LoadDir(dir string) ([]Skill, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("skill: scan %s: %w", dir, err)
	}
	var skills []Skill
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		content, err := os.ReadFile(filepath.Join(dir, e.Name(), "SKILL.md"))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("skill: read %s: %w", e.Name(), err)
		}
		sk, err := Parse(string(content))
		if err != nil {
			return nil, fmt.Errorf("skill %s: %w", e.Name(), err)
		}
		skills = append(skills, sk)
	}
	return skills, nil
}

// RegisterAll 把 skills 注册进工具注册表。每个 Skill 是一个无参数工具，
// 调用时返回 SKILL.md 正文，供模型按需加载领域指引（不执行任何脚本）。
func RegisterAll(r *tool.Registry, skills []Skill) error {
	for _, sk := range skills {
		fn := provider.ToolFunction{
			Name:        sk.Name,
			Description: sk.Description,
		}
		body := sk.Body
		if err := r.Register(fn, func(_ context.Context, _ json.RawMessage) (tool.Result, error) {
			return tool.Result{Output: body}, nil
		}); err != nil {
			return err
		}
	}
	return nil
}

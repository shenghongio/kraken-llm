package skill

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Severity 是校验发现的严重级别。
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

// Issue 是 lint / inspect 过程中发现的一条问题。
// Rule 是稳定的问题类别标识，Path 为相对 skill 目录的文件路径（可为空）。
type Issue struct {
	Severity Severity
	Rule     string
	Message  string
	Path     string
}

// ValidationResult 是一次校验的完整结果。
// 仅当没有任何 error 级问题时 Valid 才为 true；warning/info 不阻塞通过。
type ValidationResult struct {
	Valid  bool
	Issues []Issue
}

// Report 是 skill inspect 的结构化报告。
type Report struct {
	Name        string
	Directory   string
	Entry       string
	Description string
	Files       []string
	References  []string
	Scripts     []string
	Missing     []string
	Validation  ValidationResult
}

// loaded 是一个已定位并完整读取的 skill：解析结果 + 目录 + 文件清单。
type loaded struct {
	sk    Skill
	dir   string
	files []string
}

// Inspect 生成 root 下名为 name 的 skill 的结构化报告。
// name 与 skill list 展示的名字一致（frontmatter name）。
// 对缺失或损坏的 SKILL.md 会尽力返回报告，并把问题记入 Validation。
func Inspect(root, name string) (*Report, error) {
	ld, issues, err := loadForCheck(root, name)
	if err != nil {
		return nil, err
	}
	res, refs := validate(ld, issues)

	repName := ld.sk.Name
	if repName == "" {
		repName = name
	}
	rep := &Report{
		Name:        repName,
		Directory:   ld.dir,
		Entry:       filepath.Join(ld.dir, "SKILL.md"),
		Description: ld.sk.Description,
		Files:       ld.files,
		References:  refs,
		Scripts:     scriptsOf(ld.files),
		Validation:  *res,
	}
	for _, iss := range res.Issues {
		if iss.Rule == "reference-missing" {
			rep.Missing = append(rep.Missing, iss.Path)
		}
	}
	return rep, nil
}

// Lint 校验 root 下名为 name 的 skill，返回分级校验结果。
// 纯确定性实现，不依赖 LLM。定位失败（skill 不存在、扫描目录失败）返回 error；
// 定位成功后的结构与引用问题以 error/warning 发现形式返回。
func Lint(root, name string) (*ValidationResult, error) {
	ld, issues, err := loadForCheck(root, name)
	if err != nil {
		return nil, err
	}
	res, _ := validate(ld, issues)
	return res, nil
}

// loadForCheck 为 inspect/lint 定位并加载 skill，同时收集加载阶段的校验问题。
// 与 LoadDir 的「任一失败整体报错」不同，这里不因单个 skill 解析失败而中断，
// 而是把问题收集进 issues，让 inspect/lint 能完整报告一个损坏的 skill。
func loadForCheck(root, name string) (*loaded, []Issue, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, nil, fmt.Errorf("skill: scan %s: %w", root, err)
	}
	var (
		dir    string
		found  bool
		sk     Skill
		issues []Issue
	)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		d := filepath.Join(root, e.Name())
		content, err := os.ReadFile(filepath.Join(d, "SKILL.md"))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				// 无 SKILL.md：目录名匹配时也定位到它，报告缺失入口。
				if e.Name() == name {
					dir, found = d, true
					issues = append(issues, Issue{
						Severity: SeverityError,
						Rule:     "missing-skillmd",
						Message:  "SKILL.md not found",
						Path:     "SKILL.md",
					})
				}
				continue
			}
			return nil, nil, fmt.Errorf("skill: read %s: %w", e.Name(), err)
		}
		parsed, perr := Parse(string(content))
		if perr != nil {
			// 解析失败：目录名匹配时定位到它，报告 frontmatter 问题。
			if e.Name() == name {
				dir, found = d, true
				issues = append(issues, Issue{
					Severity: SeverityError,
					Rule:     "frontmatter",
					Message:  perr.Error(),
					Path:     "SKILL.md",
				})
			}
			continue
		}
		if parsed.Name == name {
			dir, found = d, true
			sk = parsed
		}
	}
	if !found {
		return nil, nil, fmt.Errorf("skill: %s: not found", name)
	}
	files, err := listFiles(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("skill: list %s: %w", dir, err)
	}
	return &loaded{sk: sk, dir: dir, files: files}, issues, nil
}

// validate 对已加载的 skill 执行结构级校验，返回分级结果与被引用的本地文件清单。
func validate(ld *loaded, base []Issue) (*ValidationResult, []string) {
	res := &ValidationResult{Issues: base}

	// 目录名与 frontmatter name 不一致时给出 warning（不一致标识符）。
	if ld.sk.Name != "" && filepath.Base(ld.dir) != ld.sk.Name {
		res.Issues = append(res.Issues, Issue{
			Severity: SeverityWarning,
			Rule:     "name-mismatch",
			Message:  fmt.Sprintf("directory %q differs from frontmatter name %q", filepath.Base(ld.dir), ld.sk.Name),
		})
	}

	refs, refIssues := checkRefs(ld.dir, ld.sk.Body)
	res.Issues = append(res.Issues, refIssues...)

	for _, iss := range res.Issues {
		if iss.Severity == SeverityError {
			res.Valid = false
			return res, refs
		}
	}
	res.Valid = true
	return res, refs
}

// listFiles 递归列出 dir 下的所有文件（相对路径、字典序），跳过 .git 目录。
func listFiles(dir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

// linkRE 匹配 Markdown 行内链接 [text](target)。
var linkRE = regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)

// schemeRE 匹配形如 "scheme:" 的协议前缀，用于识别外部资源（URL 等）。
var schemeRE = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)

// extractRefs 从 SKILL.md 正文提取本地文件引用（Markdown 链接目标）。
// 忽略外部协议与纯锚点，只保留相对路径形式的目标，去重后按字典序返回。
func extractRefs(body string) []string {
	seen := make(map[string]struct{})
	var refs []string
	for _, m := range linkRE.FindAllStringSubmatch(body, -1) {
		target := strings.TrimSpace(m[1])
		if target == "" {
			continue
		}
		// 去掉锚点，只保留文件路径部分。
		if i := strings.IndexByte(target, '#'); i >= 0 {
			target = strings.TrimSpace(target[:i])
			if target == "" {
				continue
			}
		}
		if schemeRE.MatchString(target) {
			continue
		}
		if _, ok := seen[target]; ok {
			continue
		}
		seen[target] = struct{}{}
		refs = append(refs, target)
	}
	sort.Strings(refs)
	return refs
}

// isUnsafeRef 判断引用路径是否可能穿越出 skill 目录。
func isUnsafeRef(ref string) bool {
	if strings.HasPrefix(ref, "/") {
		return true // 绝对路径
	}
	cleaned := path.Clean(ref)
	return cleaned == ".." || strings.HasPrefix(cleaned, "../")
}

// checkRefs 校验 SKILL.md 正文引用的本地文件是否安全且存在。
// 返回被引用的本地文件清单与对应问题。
func checkRefs(dir, body string) ([]string, []Issue) {
	refs := extractRefs(body)
	var issues []Issue
	for _, ref := range refs {
		if isUnsafeRef(ref) {
			issues = append(issues, Issue{
				Severity: SeverityError,
				Rule:     "reference-traversal",
				Message:  "reference escapes the skill directory",
				Path:     ref,
			})
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(ref))); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				issues = append(issues, Issue{
					Severity: SeverityError,
					Rule:     "reference-missing",
					Message:  "referenced file not found",
					Path:     ref,
				})
				continue
			}
			issues = append(issues, Issue{
				Severity: SeverityError,
				Rule:     "reference-io",
				Message:  err.Error(),
				Path:     ref,
			})
		}
	}
	return refs, issues
}

// scriptsOf 返回 files 中位于 scripts/ 子目录下的文件（脚本依赖）。
func scriptsOf(files []string) []string {
	var out []string
	for _, f := range files {
		if strings.HasPrefix(f, "scripts/") {
			out = append(out, f)
		}
	}
	return out
}

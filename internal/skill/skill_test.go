package skill

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shenghongio/kraken-llm/internal/tool"
)

func TestParse(t *testing.T) {
	content := "---\nname: k8s-troubleshooting\ndescription: 诊断 Kubernetes 集群故障\n---\n\n# 排查步骤\n\n先看 Pod 状态。\n"
	sk, err := Parse(content)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if sk.Name != "k8s-troubleshooting" {
		t.Errorf("Name = %q, want %q", sk.Name, "k8s-troubleshooting")
	}
	if sk.Description != "诊断 Kubernetes 集群故障" {
		t.Errorf("Description = %q", sk.Description)
	}
	if want := "# 排查步骤\n\n先看 Pod 状态。\n"; sk.Body != want {
		t.Errorf("Body = %q, want %q", sk.Body, want)
	}
}

func TestParseMissingFrontmatter(t *testing.T) {
	_, err := Parse("# 没有 frontmatter\n")
	if err == nil {
		t.Fatal("Parse() 应报错，但没有")
	}
	if !strings.Contains(err.Error(), "missing frontmatter") {
		t.Errorf("错误信息 = %q, 期望包含 missing frontmatter", err)
	}
}

func TestParseUnterminatedFrontmatter(t *testing.T) {
	_, err := Parse("---\nname: x\n")
	if err == nil {
		t.Fatal("Parse() 应报错，但没有")
	}
	if !strings.Contains(err.Error(), "unterminated frontmatter") {
		t.Errorf("错误信息 = %q, 期望包含 unterminated frontmatter", err)
	}
}

func TestParseMissingName(t *testing.T) {
	_, err := Parse("---\ndescription: d\n---\nbody\n")
	if err == nil {
		t.Fatal("Parse() 应报错，但没有")
	}
	if !strings.Contains(err.Error(), "missing name") {
		t.Errorf("错误信息 = %q, 期望包含 missing name", err)
	}
}

func TestParseMissingDescription(t *testing.T) {
	_, err := Parse("---\nname: x\n---\nbody\n")
	if err == nil {
		t.Fatal("Parse() 应报错，但没有")
	}
	if !strings.Contains(err.Error(), "missing description") {
		t.Errorf("错误信息 = %q, 期望包含 missing description", err)
	}
}

func TestParseInvalidName(t *testing.T) {
	_, err := Parse("---\nname: bad/name\ndescription: d\n---\nbody\n")
	if err == nil {
		t.Fatal("Parse() 应报错，但没有")
	}
	if !strings.Contains(err.Error(), "invalid name") {
		t.Errorf("错误信息 = %q, 期望包含 invalid name", err)
	}
}

func TestParseRejectsPathTraversal(t *testing.T) {
	for _, name := range []string{"../etc", "a/b", "a\\b", ".", ".."} {
		_, err := Parse("---\nname: " + name + "\ndescription: d\n---\nbody\n")
		if err == nil {
			t.Errorf("Parse(name=%q) 应报错，但没有", name)
		}
	}
}

func TestLoadDir(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "alpha", "SKILL.md"), "---\nname: alpha\ndescription: first\n---\nalpha body\n")
	mustWrite(t, filepath.Join(dir, "gamma", "SKILL.md"), "---\nname: gamma\ndescription: third\n---\ngamma body\n")
	// beta 没有 SKILL.md，应被跳过
	if err := os.MkdirAll(filepath.Join(dir, "beta"), 0o755); err != nil {
		t.Fatal(err)
	}
	// 顶层普通文件不是目录，应被忽略
	mustWrite(t, filepath.Join(dir, "README.md"), "ignore me\n")

	skills, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("LoadDir() error = %v", err)
	}
	if len(skills) != 2 {
		t.Fatalf("len(skills) = %d, want 2", len(skills))
	}
	if skills[0].Name != "alpha" || skills[1].Name != "gamma" {
		t.Errorf("顺序 = %q, %q, want alpha, gamma", skills[0].Name, skills[1].Name)
	}
	if skills[1].Body != "gamma body\n" {
		t.Errorf("gamma body = %q", skills[1].Body)
	}
}

func TestLoadDirBadSkillFails(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "good", "SKILL.md"), "---\nname: good\ndescription: d\n---\nok\n")
	mustWrite(t, filepath.Join(dir, "broken", "SKILL.md"), "---\nname: broken\n---\nmissing description\n")

	_, err := LoadDir(dir)
	if err == nil {
		t.Fatal("LoadDir() 应报错，但没有")
	}
	if !strings.Contains(err.Error(), "broken") {
		t.Errorf("错误信息 = %q, 期望包含 broken", err)
	}
}

func TestLoadDirMissingDir(t *testing.T) {
	_, err := LoadDir(filepath.Join(t.TempDir(), "not-exist"))
	if err == nil {
		t.Fatal("LoadDir() 应报错，但没有")
	}
}

func TestRegisterAll(t *testing.T) {
	r := tool.NewRegistry()
	skills := []Skill{
		{Name: "a", Description: "desc a", Body: "body a"},
		{Name: "b", Description: "desc b", Body: "body b"},
	}
	if err := RegisterAll(r, skills); err != nil {
		t.Fatalf("RegisterAll() error = %v", err)
	}

	list := r.List()
	if len(list) != 2 {
		t.Fatalf("List() len = %d, want 2", len(list))
	}
	if list[0].Function.Name != "a" || list[1].Function.Name != "b" {
		t.Errorf("List() 顺序 = %q, %q", list[0].Function.Name, list[1].Function.Name)
	}

	fn, ok := r.Get("a")
	if !ok || fn.Description != "desc a" {
		t.Errorf("Get(a) = %+v, %v", fn, ok)
	}

	res, err := r.Execute(context.Background(), "a", nil)
	if err != nil {
		t.Fatalf("Execute(a) error = %v", err)
	}
	if res.Output != "body a" || res.IsError {
		t.Errorf("Execute(a) = %+v", res)
	}
}

func TestRegisterAllDuplicateFails(t *testing.T) {
	r := tool.NewRegistry()
	skills := []Skill{
		{Name: "dup", Description: "d1", Body: "b1"},
		{Name: "dup", Description: "d2", Body: "b2"},
	}
	if err := RegisterAll(r, skills); err == nil {
		t.Fatal("RegisterAll() 重复名应报错，但没有")
	}
}

// mustWrite 创建父目录并写入文件内容。
func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

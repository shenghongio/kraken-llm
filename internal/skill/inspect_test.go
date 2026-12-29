package skill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeSkill 在 root 下创建 dirName 目录，写入 SKILL.md（frontmatter+body）与额外文件。
func writeSkill(t *testing.T, root, dirName, frontmatter, body string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(root, dirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(frontmatter+body), 0o644); err != nil {
		t.Fatal(err)
	}
	for rel, data := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// hasRule 判断 issues 中是否存在指定规则与级别的发现。
func hasRule(issues []Issue, rule string, sev Severity) bool {
	for _, iss := range issues {
		if iss.Rule == rule && iss.Severity == sev {
			return true
		}
	}
	return false
}

func TestInspect(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "foo",
		"---\nname: foo\ndescription: test skill\n---\n",
		"\n# Guide\n\nSee [guide](references/guide.md).\n",
		map[string]string{
			"references/guide.md": "# Guide\n",
			"scripts/run.sh":      "#!/bin/sh\n",
		})

	rep, err := Inspect(root, "foo")
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	if rep.Name != "foo" {
		t.Errorf("Name = %q, want foo", rep.Name)
	}
	if rep.Description != "test skill" {
		t.Errorf("Description = %q", rep.Description)
	}
	if !rep.Validation.Valid {
		t.Errorf("Validation.Valid = false, want true; issues = %+v", rep.Validation.Issues)
	}
	// Files 应含入口、引用与脚本。
	wantFiles := map[string]bool{"SKILL.md": true, "references/guide.md": true, "scripts/run.sh": true}
	for _, f := range rep.Files {
		delete(wantFiles, f)
	}
	if len(wantFiles) != 0 {
		t.Errorf("Files 缺少: %v（实际 %v）", wantFiles, rep.Files)
	}
	if len(rep.References) != 1 || rep.References[0] != "references/guide.md" {
		t.Errorf("References = %v, want [references/guide.md]", rep.References)
	}
	if len(rep.Scripts) != 1 || rep.Scripts[0] != "scripts/run.sh" {
		t.Errorf("Scripts = %v, want [scripts/run.sh]", rep.Scripts)
	}
	if len(rep.Missing) != 0 {
		t.Errorf("Missing = %v, want empty", rep.Missing)
	}
}

func TestInspectNotFound(t *testing.T) {
	root := t.TempDir()
	_, err := Inspect(root, "missing")
	if err == nil {
		t.Fatal("Inspect() 应报 not found，但没有")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("错误信息 = %q, 期望包含 not found", err)
	}
}

func TestInspectMissingSKILLMD(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	rep, err := Inspect(root, "empty")
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	if rep.Validation.Valid {
		t.Error("Validation.Valid = true, want false（缺失 SKILL.md）")
	}
	if !hasRule(rep.Validation.Issues, "missing-skillmd", SeverityError) {
		t.Errorf("Issues 应含 missing-skillmd error: %+v", rep.Validation.Issues)
	}
}

func TestLintValid(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "foo",
		"---\nname: foo\ndescription: d\n---\n",
		"\nSee [guide](references/guide.md).\n",
		map[string]string{"references/guide.md": "x"})

	res, err := Lint(root, "foo")
	if err != nil {
		t.Fatalf("Lint() error = %v", err)
	}
	if !res.Valid {
		t.Errorf("Valid = false, want true; issues = %+v", res.Issues)
	}
}

func TestLintMissingName(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "foo",
		"---\ndescription: d\n---\n",
		"\nbody\n", nil)

	res, err := Lint(root, "foo")
	if err != nil {
		t.Fatalf("Lint() error = %v", err)
	}
	if res.Valid {
		t.Error("Valid = true, want false（缺失 name）")
	}
	if !hasRule(res.Issues, "frontmatter", SeverityError) {
		t.Errorf("Issues 应含 frontmatter error: %+v", res.Issues)
	}
}

func TestLintReferenceMissing(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "foo",
		"---\nname: foo\ndescription: d\n---\n",
		"\nSee [guide](references/missing.md).\n", nil)

	res, err := Lint(root, "foo")
	if err != nil {
		t.Fatalf("Lint() error = %v", err)
	}
	if res.Valid {
		t.Error("Valid = true, want false（引用缺失）")
	}
	if !hasRule(res.Issues, "reference-missing", SeverityError) {
		t.Errorf("Issues 应含 reference-missing error: %+v", res.Issues)
	}
}

func TestLintReferenceTraversal(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "foo",
		"---\nname: foo\ndescription: d\n---\n",
		"\nSee [x](../outside.md).\n", nil)

	res, err := Lint(root, "foo")
	if err != nil {
		t.Fatalf("Lint() error = %v", err)
	}
	if !hasRule(res.Issues, "reference-traversal", SeverityError) {
		t.Errorf("Issues 应含 reference-traversal error: %+v", res.Issues)
	}
}

func TestLintReferenceAbsolute(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "foo",
		"---\nname: foo\ndescription: d\n---\n",
		"\nSee [x](/etc/passwd).\n", nil)

	res, err := Lint(root, "foo")
	if err != nil {
		t.Fatalf("Lint() error = %v", err)
	}
	if !hasRule(res.Issues, "reference-traversal", SeverityError) {
		t.Errorf("Issues 应含 reference-traversal error: %+v", res.Issues)
	}
}

func TestLintExternalURLIgnored(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "foo",
		"---\nname: foo\ndescription: d\n---\n",
		"\nSee [docs](https://example.com/x.md) and [anchor](#sec).\n", nil)

	res, err := Lint(root, "foo")
	if err != nil {
		t.Fatalf("Lint() error = %v", err)
	}
	if !res.Valid {
		t.Errorf("Valid = false, want true; issues = %+v", res.Issues)
	}
	if len(res.Issues) != 0 {
		t.Errorf("外部 URL / 锚点不应产生 issue: %+v", res.Issues)
	}
}

func TestLintNameMismatch(t *testing.T) {
	root := t.TempDir()
	// 目录名 dirfoo，frontmatter name skillfoo：按 name 定位到，但目录名不一致。
	writeSkill(t, root, "dirfoo",
		"---\nname: skillfoo\ndescription: d\n---\n",
		"\nbody\n", nil)

	res, err := Lint(root, "skillfoo")
	if err != nil {
		t.Fatalf("Lint() error = %v", err)
	}
	if !res.Valid {
		t.Errorf("Valid = false, want true（name-mismatch 只是 warning）; issues = %+v", res.Issues)
	}
	if !hasRule(res.Issues, "name-mismatch", SeverityWarning) {
		t.Errorf("Issues 应含 name-mismatch warning: %+v", res.Issues)
	}
}

func TestExtractRefs(t *testing.T) {
	body := "See [a](references/a.md), [dup](references/a.md), [ext](https://x.com/y.md), [anchor](#sec), [sh](scripts/run.sh)."
	got := extractRefs(body)
	want := []string{"references/a.md", "scripts/run.sh"}
	if len(got) != len(want) {
		t.Fatalf("extractRefs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("extractRefs[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestIsUnsafeRef(t *testing.T) {
	for _, ref := range []string{"../x", "a/../../b", "/abs", ".."} {
		if !isUnsafeRef(ref) {
			t.Errorf("isUnsafeRef(%q) = false, want true", ref)
		}
	}
	for _, ref := range []string{"a/b", "references/guide.md", "./x"} {
		if isUnsafeRef(ref) {
			t.Errorf("isUnsafeRef(%q) = true, want false", ref)
		}
	}
}

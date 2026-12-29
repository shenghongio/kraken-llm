package skill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadFiles(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "demo", "---\nname: demo\ndescription: d\n---\n", "body\n",
		map[string]string{"refs/a.md": "hello a"})

	sk, files, err := LoadFiles(root, "demo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sk.Name != "demo" {
		t.Errorf("skill name = %q, want demo", sk.Name)
	}
	paths := map[string]string{}
	for _, f := range files {
		paths[f.Path] = f.Content
	}
	if !strings.Contains(paths["SKILL.md"], "body") {
		t.Errorf("SKILL.md content = %q, want body", paths["SKILL.md"])
	}
	if paths["refs/a.md"] != "hello a" {
		t.Errorf("refs/a.md = %q, want hello a", paths["refs/a.md"])
	}
}

func TestLoadFilesNotFound(t *testing.T) {
	root := t.TempDir()
	if _, _, err := LoadFiles(root, "nope"); err == nil {
		t.Fatal("expected error for missing skill")
	}
}

func TestLoadFilesBrokenSkillMD(t *testing.T) {
	root := t.TempDir()
	// 目录存在但 SKILL.md 没有有效 frontmatter，审计需要有效内容，应报错。
	dir := filepath.Join(root, "broken")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("no frontmatter"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadFiles(root, "broken"); err == nil {
		t.Fatal("expected error for broken SKILL.md")
	}
}

// TestLoadFilesSkipsSymlink 验证符号链接被跳过，防止目录穿越读取 skill 外文件。
func TestLoadFilesSkipsSymlink(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "demo", "---\nname: demo\ndescription: d\n---\n", "body\n", nil)

	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "demo", "link.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}

	_, files, err := LoadFiles(root, "demo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, f := range files {
		if f.Path == "link.txt" {
			t.Fatal("symlink must be skipped")
		}
	}
}

// TestLoadFilesSkipsSymlinkDir 验证符号链接目录不会被遍历，防止目录穿越读取外部目录内容。
func TestLoadFilesSkipsSymlinkDir(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "demo", "---\nname: demo\ndescription: d\n---\n", "body\n", nil)

	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "demo", "linked-dir")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}

	_, files, err := LoadFiles(root, "demo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, f := range files {
		if strings.HasPrefix(f.Path, "linked-dir") {
			t.Fatalf("symlinked dir must not be traversed: %q", f.Path)
		}
	}
}

// TestLoadFilesSkipsGit 验证 .git 目录不会进入审计文件清单。
func TestLoadFilesSkipsGit(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "demo", "---\nname: demo\ndescription: d\n---\n", "body\n", nil)
	gitDir := filepath.Join(root, "demo", ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "config"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, files, err := LoadFiles(root, "demo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, f := range files {
		if f.Path == ".git" || strings.HasPrefix(f.Path, ".git/") {
			t.Fatalf(".git must be skipped: %q", f.Path)
		}
	}
}

package skill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstall(t *testing.T) {
	src := t.TempDir()
	mustWrite(t, filepath.Join(src, "SKILL.md"), "---\nname: demo\ndescription: a demo skill\n---\n# 正文\n")
	mustWrite(t, filepath.Join(src, "references", "guide.md"), "guide content\n")

	dst := filepath.Join(t.TempDir(), "skills")
	sk, err := Install(src, dst)
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if sk.Name != "demo" {
		t.Errorf("Name = %q, want demo", sk.Name)
	}

	// SKILL.md 与 references 都应被完整复制。
	if _, err := os.Stat(filepath.Join(dst, "demo", "SKILL.md")); err != nil {
		t.Errorf("SKILL.md 未安装: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dst, "demo", "references", "guide.md"))
	if err != nil || string(data) != "guide content\n" {
		t.Errorf("references 未复制: %v %q", err, data)
	}
}

func TestInstallConflict(t *testing.T) {
	src := t.TempDir()
	mustWrite(t, filepath.Join(src, "SKILL.md"), "---\nname: demo\ndescription: d\n---\nbody\n")
	dst := filepath.Join(t.TempDir(), "skills")

	if _, err := Install(src, dst); err != nil {
		t.Fatalf("首次 Install() error = %v", err)
	}
	_, err := Install(src, dst)
	if err == nil {
		t.Fatal("同名重复安装应报 already installed，但没有")
	}
	if !strings.Contains(err.Error(), "already installed") {
		t.Errorf("错误信息 = %q, 期望包含 already installed", err)
	}
}

func TestInstallSourceNotDir(t *testing.T) {
	src := filepath.Join(t.TempDir(), "file.txt")
	mustWrite(t, src, "not a dir\n")

	_, err := Install(src, filepath.Join(t.TempDir(), "skills"))
	if err == nil {
		t.Fatal("源不是目录应报错，但没有")
	}
	if !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("错误信息 = %q, 期望包含 not a directory", err)
	}
}

func TestInstallMissingSKILL(t *testing.T) {
	src := t.TempDir() // 空目录，无 SKILL.md
	_, err := Install(src, filepath.Join(t.TempDir(), "skills"))
	if err == nil {
		t.Fatal("缺少 SKILL.md 应报错，但没有")
	}
}

func TestInstallSkipsSymlink(t *testing.T) {
	src := t.TempDir()
	mustWrite(t, filepath.Join(src, "SKILL.md"), "---\nname: demo\ndescription: d\n---\nbody\n")

	// 源目录内放一个指向目录外的符号链接，安装时应跳过而不是跟随。
	outside := filepath.Join(t.TempDir(), "secret.txt")
	mustWrite(t, outside, "secret\n")
	if err := os.Symlink(outside, filepath.Join(src, "link.txt")); err != nil {
		t.Skipf("当前环境不支持符号链接: %v", err)
	}

	dst := filepath.Join(t.TempDir(), "skills")
	if _, err := Install(src, dst); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dst, "demo", "link.txt")); err == nil {
		t.Error("符号链接不应被复制进安装目录")
	}
}

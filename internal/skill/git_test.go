package skill

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// requireGit 检查系统是否有 git，没有则跳过（Git 安装依赖系统 git）。
func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
}

// runGit 在 dir 下执行 git 命令，失败直接终止测试。
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// initRepo 创建并提交一个本地 git 仓库，返回仓库路径。
func initRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		mustWrite(t, filepath.Join(dir, name), content)
	}
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "config", "user.email", "test@example.com")
	runGit(t, dir, "config", "user.name", "test")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "init")
	return dir
}

func TestInstallFromGitRoot(t *testing.T) {
	requireGit(t)
	repo := initRepo(t, map[string]string{
		"SKILL.md": "---\nname: demo\ndescription: from git\n---\nbody\n",
	})
	dst := filepath.Join(t.TempDir(), "skills")

	sk, err := InstallFromGit(repo, "", dst)
	if err != nil {
		t.Fatalf("InstallFromGit() error = %v", err)
	}
	if sk.Name != "demo" {
		t.Errorf("Name = %q, want demo", sk.Name)
	}

	// 来源元数据应记录 commit，供追踪。
	data, err := os.ReadFile(filepath.Join(dst, "demo", ".kraken-source.json"))
	if err != nil {
		t.Fatalf("读取 source meta: %v", err)
	}
	if !strings.Contains(string(data), `"commit": "`) {
		t.Errorf("meta 缺少 commit: %s", data)
	}
	// .git 元数据不应被复制进安装目录。
	if _, err := os.Stat(filepath.Join(dst, "demo", ".git")); err == nil {
		t.Error(".git 不应被复制进安装目录")
	}
}

func TestInstallFromGitSubdir(t *testing.T) {
	requireGit(t)
	repo := initRepo(t, map[string]string{
		"my-skill/SKILL.md": "---\nname: sub\ndescription: subdir skill\n---\nbody\n",
		"README.md":         "top level\n",
	})
	dst := filepath.Join(t.TempDir(), "skills")

	sk, err := InstallFromGit(repo, "my-skill", dst)
	if err != nil {
		t.Fatalf("InstallFromGit() error = %v", err)
	}
	if sk.Name != "sub" {
		t.Errorf("Name = %q, want sub", sk.Name)
	}
	if _, err := os.Stat(filepath.Join(dst, "sub", "SKILL.md")); err != nil {
		t.Errorf("SKILL.md 未安装: %v", err)
	}
}

func TestInstallFromGitSubdirEscape(t *testing.T) {
	requireGit(t)
	repo := initRepo(t, map[string]string{
		"SKILL.md": "---\nname: demo\ndescription: d\n---\nbody\n",
	})
	_, err := InstallFromGit(repo, "../escape", filepath.Join(t.TempDir(), "skills"))
	if err == nil {
		t.Fatal("subdir 穿越仓库应报错，但没有")
	}
	if !strings.Contains(err.Error(), "escape") {
		t.Errorf("错误信息 = %q, 期望包含 escape", err)
	}
}

func TestInstallFromGitNoSKILL(t *testing.T) {
	requireGit(t)
	repo := initRepo(t, map[string]string{"README.md": "no skill\n"})
	_, err := InstallFromGit(repo, "", filepath.Join(t.TempDir(), "skills"))
	if err == nil {
		t.Fatal("仓库根无 SKILL.md 应报错，但没有")
	}
	if !strings.Contains(err.Error(), "SKILL.md not found") {
		t.Errorf("错误信息 = %q, 期望包含 SKILL.md not found", err)
	}
}

func TestValidSubdir(t *testing.T) {
	ok := []string{"a", "a/b", "my-skill"}
	for _, s := range ok {
		if err := validSubdir(s); err != nil {
			t.Errorf("validSubdir(%q) = %v, 期望通过", s, err)
		}
	}
	bad := []string{"..", "../x", "a/../../x", "/abs", ""}
	for _, s := range bad {
		if err := validSubdir(s); err == nil {
			t.Errorf("validSubdir(%q) 应报错，但没有", s)
		}
	}
}

func TestSanitizeGitURL(t *testing.T) {
	cases := map[string]string{
		"https://token@github.com/o/r.git": "https://github.com/o/r.git",
		"https://user:pass@host/o/r":       "https://host/o/r",
		"git@github.com:o/r.git":           "git@github.com:o/r.git", // ssh 格式不含 userinfo，不变
		"https://github.com/o/r":           "https://github.com/o/r",
	}
	for in, want := range cases {
		if got := sanitizeGitURL(in); got != want {
			t.Errorf("sanitizeGitURL(%q) = %q, want %q", in, got, want)
		}
	}
}

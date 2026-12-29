package skill

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// gitCloneTimeout 是 git clone / rev-parse 的超时，防止网络问题导致命令挂起（生产使用）。
const gitCloneTimeout = 2 * time.Minute

// SourceMeta 记录一次安装的来源信息，用于追踪与后续卸载校验（§6.3 来源可追踪）。
type SourceMeta struct {
	Source      string    `json:"source"`
	Subdir      string    `json:"subdir,omitempty"`
	Commit      string    `json:"commit,omitempty"`
	InstalledAt time.Time `json:"installed_at"`
}

// InstallFromGit 从 Git 仓库安装 skill。subdir 是仓库内 skill 所在子目录（空表示仓库根目录）。
// 流程：限时浅克隆到临时目录 → 定位 skill 目录 → 复用 Install 校验与原子切换 → 写入来源元数据。
// 整个过程只克隆与读取，不执行仓库内任何脚本（§9 安全边界）。
func InstallFromGit(url, subdir, dstDir string) (Skill, error) {
	tmp, err := os.MkdirTemp("", "kraken-skill-")
	if err != nil {
		return Skill{}, fmt.Errorf("skill: install: %w", err)
	}
	defer os.RemoveAll(tmp)

	ctx, cancel := context.WithTimeout(context.Background(), gitCloneTimeout)
	defer cancel()

	if err := gitClone(ctx, url, tmp); err != nil {
		return Skill{}, err
	}

	// 定位 skill 目录：默认仓库根，--subdir 指定则用子目录（校验防穿越）。
	skillDir := tmp
	if subdir != "" {
		if err := validSubdir(subdir); err != nil {
			return Skill{}, err
		}
		skillDir = filepath.Join(tmp, filepath.FromSlash(subdir))
	}

	if _, err := os.Stat(filepath.Join(skillDir, "SKILL.md")); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Skill{}, fmt.Errorf("skill: install: SKILL.md not found (specify --subdir)")
		}
		return Skill{}, fmt.Errorf("skill: install: %w", err)
	}

	sk, err := Install(skillDir, dstDir)
	if err != nil {
		return Skill{}, err
	}

	// 记录来源与 commit，便于追踪；写入失败则回滚已安装目录，保证原子性。
	commit, _ := gitRevParse(ctx, tmp)
	meta := SourceMeta{Source: url, Subdir: subdir, Commit: commit, InstalledAt: time.Now()}
	if err := writeMeta(filepath.Join(dstDir, sk.Name), meta); err != nil {
		os.RemoveAll(filepath.Join(dstDir, sk.Name))
		return Skill{}, fmt.Errorf("skill: install: write source meta: %w", err)
	}
	return sk, nil
}

// gitClone 限时浅克隆。url 用 "--" 与选项隔开，防止被当作 git 选项注入；
// 错误信息里的 url 与 git 自身输出都经过脱敏，避免泄露内嵌的 token。
func gitClone(ctx context.Context, url, dst string) error {
	cmd := exec.CommandContext(ctx, "git", "clone", "--depth", "1", "-q", "--", url, dst)
	out, err := cmd.CombinedOutput()
	if err != nil {
		safeURL := sanitizeGitURL(url)
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("skill: install: git clone %s: timed out", safeURL)
		}
		// git 失败输出可能回显含 token 的 url，替换为脱敏后的形式。
		safeOut := strings.ReplaceAll(string(out), url, safeURL)
		return fmt.Errorf("skill: install: git clone %s: %w: %s", safeURL, err, strings.TrimSpace(safeOut))
	}
	return nil
}

// gitRevParse 返回仓库当前 HEAD 的 commit，用于来源追踪。失败时返回空串。
func gitRevParse(ctx context.Context, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// validSubdir 校验仓库内子目录路径：必须相对、且不穿越出仓库。
func validSubdir(s string) error {
	if s == "" {
		return errors.New("skill: install: empty subdir")
	}
	if filepath.IsAbs(s) || strings.HasPrefix(s, "/") {
		return errors.New("skill: install: subdir must be a relative path")
	}
	clean := filepath.Clean(s)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return errors.New("skill: install: subdir must not escape the repository")
	}
	return nil
}

// writeMeta 把来源元数据写入已安装目录，作为 Kraken 管理标记与追踪依据。
func writeMeta(dir string, meta SourceMeta) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ".kraken-source.json"), data, 0o644)
}

// sanitizeGitURL 去掉 URL 中的 userinfo（如 token），避免在错误信息里泄露凭证。
func sanitizeGitURL(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		rest := u[i+3:]
		if j := strings.Index(rest, "@"); j >= 0 {
			return u[:i+3] + rest[j+1:]
		}
	}
	return u
}

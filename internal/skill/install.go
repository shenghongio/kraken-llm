package skill

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Install 把一个本地 skill 目录安装到 dstDir/<name>/。
// 流程：校验源目录与 SKILL.md → 复制到临时目录 → 二次校验 → 原子重命名切换。
// 目标同名已存在时默认不覆盖，返回错误；整个过程不执行任何脚本或命令（§9 安全边界）。
func Install(srcDir, dstDir string) (Skill, error) {
	info, err := os.Stat(srcDir)
	if err != nil {
		return Skill{}, fmt.Errorf("skill: install: %w", err)
	}
	if !info.IsDir() {
		return Skill{}, fmt.Errorf("skill: install: %s: not a directory", srcDir)
	}

	// 解析并校验源目录的 SKILL.md，name 不合法时在这里就拦下。
	content, err := os.ReadFile(filepath.Join(srcDir, "SKILL.md"))
	if err != nil {
		return Skill{}, fmt.Errorf("skill: install: %w", err)
	}
	sk, err := Parse(string(content))
	if err != nil {
		return Skill{}, fmt.Errorf("skill: install: %s: %w", srcDir, err)
	}

	// 目标已存在 → 不静默覆盖，明确提示冲突。
	dst := filepath.Join(dstDir, sk.Name)
	if _, err := os.Stat(dst); err == nil {
		return Skill{}, fmt.Errorf("skill: install: %s: already installed (remove it first)", sk.Name)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Skill{}, fmt.Errorf("skill: install: %w", err)
	}

	// 确保安装根目录存在。
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return Skill{}, fmt.Errorf("skill: install: %w", err)
	}

	// 在临时目录里完成复制与校验，确认无误后再原子切换，避免留下半成品目录。
	tmp, err := os.MkdirTemp(dstDir, ".install-"+sk.Name+"-")
	if err != nil {
		return Skill{}, fmt.Errorf("skill: install: %w", err)
	}
	defer os.RemoveAll(tmp) // rename 成功后 tmp 已不存在，这里只是兜底清理

	if err := copyDir(srcDir, tmp); err != nil {
		return Skill{}, fmt.Errorf("skill: install: copy: %w", err)
	}
	// 复制后二次校验临时目录内的 SKILL.md，确认结构完整。
	installed, err := os.ReadFile(filepath.Join(tmp, "SKILL.md"))
	if err != nil {
		return Skill{}, fmt.Errorf("skill: install: verify: %w", err)
	}
	if _, err := Parse(string(installed)); err != nil {
		return Skill{}, fmt.Errorf("skill: install: verify: %w", err)
	}

	if err := os.Rename(tmp, dst); err != nil {
		return Skill{}, fmt.Errorf("skill: install: %w", err)
	}
	return sk, nil
}

// copyDir 递归复制目录内容到 dst，只复制普通文件与子目录，
// 跳过符号链接等特殊文件，避免跟随链接逃逸出安装目录。
func copyDir(src, dst string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		s := filepath.Join(src, e.Name())
		d := filepath.Join(dst, e.Name())
		switch {
		case e.IsDir():
			if e.Name() == ".git" {
				continue // VCS 元数据不属于 skill 内容，不复制
			}
			if err := copyDir(s, d); err != nil {
				return err
			}
		case e.Type().IsRegular():
			info, err := e.Info()
			if err != nil {
				return err
			}
			data, err := os.ReadFile(s)
			if err != nil {
				return err
			}
			if err := os.WriteFile(d, data, info.Mode().Perm()); err != nil {
				return err
			}
		default:
			// 符号链接、设备文件等一律跳过，不跟随。
		}
	}
	return nil
}

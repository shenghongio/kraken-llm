package cli

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/shenghongio/kraken-llm/internal/skill"
)

// newSkillAddCmd 构建 sk add 命令（install 为兼容别名），
// 从本地目录或 Git 仓库安装一个 skill 到技能目录。
func (a *App) newSkillAddCmd() *cobra.Command {
	var (
		dir    string
		subdir string
	)
	cmd := &cobra.Command{
		Use:     "add <path|git-url>",
		Aliases: []string{"install"},
		Short:   "install a skill from a local path or git url",
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				a.errorf("skill install: source path is required")
				return &ExitError{Code: exitUsage}
			}
			src := args[0]

			var (
				sk  skill.Skill
				err error
			)
			if isGitURL(src) {
				sk, err = skill.InstallFromGit(src, subdir, dir)
			} else {
				sk, err = skill.Install(src, dir)
			}
			if err != nil {
				a.errorf("skill install: %v", err)
				return &ExitError{Code: exitUsage}
			}
			dst := filepath.Join(dir, sk.Name)
			if abs, err := filepath.Abs(dst); err == nil {
				dst = abs
			}
			fmt.Fprintf(a.Stdout, "installed %s -> %s\n", sk.Name, dst)
			// 装到非默认目录时明确提示，避免用户 install 后 list（默认目录）找不到而困惑。
			if normDir(dir) != normDir(defaultSkillDir()) {
				fmt.Fprintf(a.Stdout, "note: installed outside the default skills dir; use `krai sk ls --dir %s`\n", dir)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", defaultSkillDir(), "skills directory")
	cmd.Flags().StringVar(&subdir, "subdir", "", "subdirectory within the git repo that contains the skill")
	return cmd
}

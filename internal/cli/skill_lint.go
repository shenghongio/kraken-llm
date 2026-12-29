package cli

import (
	"github.com/spf13/cobra"

	"github.com/shenghongio/kraken-llm/internal/skill"
)

// newSkillLintCmd 构建 sk lint 命令，校验指定技能的结构与引用。
// 有 error 级发现时返回非零退出码，便于脚本判断「是否通过」。
func (a *App) newSkillLintCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "lint <name>",
		Short: "lint a skill's structure and references",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				a.errorf("skill lint: name is required")
				return &ExitError{Code: exitUsage}
			}
			name := args[0]

			res, err := skill.Lint(dir, name)
			if err != nil {
				a.errorf("skill lint: %v", err)
				return &ExitError{Code: exitUsage}
			}
			printLint(a.Stdout, name, res)
			if !res.Valid {
				return &ExitError{Code: exitRuntime}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", defaultSkillDir(), "skills directory")
	return cmd
}

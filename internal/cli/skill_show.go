package cli

import (
	"github.com/spf13/cobra"

	"github.com/shenghongio/kraken-llm/internal/skill"
)

// newSkillShowCmd 构建 sk show 命令（inspect 为兼容别名），
// 生成指定技能的结构化报告。
func (a *App) newSkillShowCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:     "show <name>",
		Aliases: []string{"inspect"},
		Short:   "show a skill's detail report",
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				a.errorf("skill inspect: name is required")
				return &ExitError{Code: exitUsage}
			}
			name := args[0]

			rep, err := skill.Inspect(dir, name)
			if err != nil {
				a.errorf("skill inspect: %v", err)
				return &ExitError{Code: exitUsage}
			}
			printReport(a.Stdout, rep)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", defaultSkillDir(), "skills directory")
	return cmd
}

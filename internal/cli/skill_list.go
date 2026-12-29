package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shenghongio/kraken-llm/internal/skill"
	"github.com/shenghongio/kraken-llm/internal/tool"
)

// newSkillListCmd 构建 sk ls 命令（list 为兼容别名），列出已安装的 skill。
func (a *App) newSkillListCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   "list installed skills",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			skills, err := skill.LoadDir(dir)
			if err != nil {
				a.errorf("skill list: %v", err)
				return &ExitError{Code: exitUsage}
			}
			if len(skills) == 0 {
				fmt.Fprintf(a.Stdout, "no skills found in %s\n", normDir(dir))
				return nil
			}

			// 走一遍注册，验证同名冲突等校验；结果暂存，后续 Agent Loop 直接复用。
			reg := tool.NewRegistry()
			if err := skill.RegisterAll(reg, skills); err != nil {
				a.errorf("skill list: %v", err)
				return &ExitError{Code: exitUsage}
			}
			for _, s := range skills {
				fmt.Fprintf(a.Stdout, "%-24s %s\n", s.Name, s.Description)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", defaultSkillDir(), "skills directory")
	return cmd
}

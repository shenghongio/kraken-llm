package cli

import (
	"github.com/spf13/cobra"
)

// newSkillCmd 构建 sk 命令（skill 为兼容别名），承载 Skill 管理子命令。
func (a *App) newSkillCmd(configPath, modelName *string, verbose *bool) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "sk",
		Aliases: []string{"skill"},
		Short:   "manage skills",
	}
	cmd.AddCommand(
		a.newSkillListCmd(),
		a.newSkillAddCmd(),
		a.newSkillShowCmd(),
		a.newSkillLintCmd(),
		a.newSkillAuditCmd(configPath, modelName, verbose),
	)
	return cmd
}

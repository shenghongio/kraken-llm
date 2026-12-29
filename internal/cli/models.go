package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shenghongio/kraken-llm/internal/config"
)

// newModelsCmd 构建 ls 命令（models 为兼容别名），列出配置中的模型。
func (a *App) newModelsCmd(configPath *string) *cobra.Command {
	return &cobra.Command{
		Use:     "ls",
		Aliases: []string{"models"},
		Short:   "list models from config",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.LoadConfig(*configPath)
			if err != nil {
				// 类别前缀由 config 包自带，这里不能再加。
				a.errorf("models: %v", err)
				return &ExitError{Code: exitUsage}
			}
			for _, m := range cfg.Models {
				marker := "  "
				if m.Name == cfg.DefaultModel {
					marker = "* "
				}
				fmt.Fprintf(a.Stdout, "%s%-24s %s\n", marker, m.Name, m.Provider)
			}
			return nil
		},
	}
}

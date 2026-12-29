package cli

import (
	"github.com/spf13/cobra"
)

// buildRootCmd 组装根命令与全部子命令，统一挂载全局 PersistentFlags。
// 根命令不设置 RunE：无参数执行时 Cobra 自动显示帮助并返回 0。
func (a *App) buildRootCmd() *cobra.Command {
	var (
		configPath = defaultConfigPath
		modelName  string
		verbose    bool
	)
	root := &cobra.Command{
		Use:           "krai",
		Short:         "unified CLI for LLM providers",
		SilenceErrors: true,
		SilenceUsage:  true,
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: true,
		},
	}

	pf := root.PersistentFlags()
	pf.StringVarP(&configPath, "config", "c", defaultConfigPath, "path to config file")
	pf.StringVarP(&modelName, "model", "m", "", "model name from config")
	pf.BoolVarP(&verbose, "verbose", "v", false, "print request observability to Stderr")

	root.AddCommand(
		a.newAskCmd(&configPath, &modelName, &verbose),
		a.newChatCmd(&configPath, &modelName, &verbose),
		a.newModelsCmd(&configPath),
		a.newVersionCmd(),
		a.newSkillCmd(&configPath, &modelName, &verbose),
	)
	return root
}

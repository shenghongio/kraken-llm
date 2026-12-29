package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

// newVersionCmd 构建 ver 命令（version 为兼容别名），输出版本号与构建信息。
func (a *App) newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "ver",
		Aliases: []string{"version"},
		Short:   "print version",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintf(a.Stdout, "krai: %s\n", Version)
			return nil
		},
	}
}

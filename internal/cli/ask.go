package cli

import (
	"context"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
)

// newAskCmd 构建 ask 命令：一次性问答，--stream 流式输出。
func (a *App) newAskCmd(configPath, modelName *string, verbose *bool) *cobra.Command {
	var (
		system string
		stream bool
	)
	cmd := &cobra.Command{
		Use:   "ask [prompt]",
		Short: "ask a one-shot question",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// 提示词由剩余参数拼成，允许不加引号直接写成多个词。
			prompt := strings.TrimSpace(strings.Join(args, " "))
			if prompt == "" {
				a.errorf("ask: prompt is required")
				return &ExitError{Code: exitUsage}
			}
			// 业务编排交给 Application 层，准备会话（配置/模型/Provider/请求）。
			app := &Application{Stdout: a.Stdout, Stderr: a.Stderr}
			s, err := app.Prepare(*configPath, *modelName, system, prompt, stream, *verbose)
			if err != nil {
				a.errorf("ask: %v", err)
				return &ExitError{Code: exitUsage}
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			if code := app.Run(ctx, s, stream); code != exitOK {
				return &ExitError{Code: code}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&system, "system", "s", "", "system instruction prepended to the conversation")
	cmd.Flags().BoolVar(&stream, "stream", false, "stream the reply token by token")
	return cmd
}

package cli

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/shenghongio/kraken-llm/internal/audit"
	"github.com/shenghongio/kraken-llm/internal/skill"
)

// newSkillAuditCmd 构建 sk audit 命令，对指定技能执行需求审计。
func (a *App) newSkillAuditCmd(configPath, modelName *string, verbose *bool) *cobra.Command {
	var (
		dir        string
		inputPath  string
		format     = "markdown"
		outputPath string
	)
	cmd := &cobra.Command{
		Use:   "audit <name> <requirement-file>",
		Short: "audit a skill against a requirement document",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runSkillAudit(*configPath, *modelName, *verbose, dir, inputPath, format, outputPath, args)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", defaultSkillDir(), "skills directory")
	cmd.Flags().StringVarP(&inputPath, "input", "f", "", "path to the requirement document (markdown)")
	cmd.Flags().StringVar(&format, "format", "markdown", "report format (markdown|json)")
	cmd.Flags().StringVar(&outputPath, "output", "", "write report to a file instead of stdout")
	return cmd
}

// runSkillAudit 执行审计业务逻辑（全程只读），返回 ExitError 或 nil。
//
// 退出码语义：0 无阻塞问题；1 存在 missing/conflict；2 用法/输入/配置错误；
// 3 模型调用、输出解析或审计执行失败。
func (a *App) runSkillAudit(configPath, modelName string, verbose bool, dir, inputPath, format, outputPath string, args []string) error {
	if len(args) == 0 {
		a.errorf("skill audit: name is required")
		return &ExitError{Code: exitUsage}
	}
	name := args[0]
	// 需求文件可通过 --input/-f，或作为第二个位置参数传入。
	reqFile := inputPath
	if reqFile == "" {
		if len(args) < 2 {
			a.errorf("skill audit: requirement file is required (use --input/-f or pass as positional)")
			return &ExitError{Code: exitUsage}
		}
		reqFile = args[1]
	}
	if format != "markdown" && format != "json" {
		a.errorf("skill audit: invalid --format %q (want markdown|json)", format)
		return &ExitError{Code: exitUsage}
	}

	// 需求文档只从显式指定的路径读取，超限直接报错、不截断。
	req, err := readRequirement(reqFile)
	if err != nil {
		a.errorf("skill audit: %v", err)
		return &ExitError{Code: exitUsage}
	}

	// skill 文件沿用现有 Loader 与路径安全校验，总量独立受限。
	sk, files, err := skill.LoadFiles(dir, name)
	if err != nil {
		a.errorf("skill audit: %v", err)
		return &ExitError{Code: exitUsage}
	}

	// 复用 Application 的完整准备链（配置→模型→密钥→provider）。
	app := &Application{Stdout: a.Stdout, Stderr: a.Stderr}
	s, err := app.Prepare(configPath, modelName, "", "", false, verbose)
	if err != nil {
		a.errorf("skill audit: %v", err)
		return &ExitError{Code: exitUsage}
	}

	aud := audit.NewLLMAuditor(s.client, audit.Options{})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rep, err := aud.Audit(ctx, audit.AuditContext{
		Skill:        sk,
		Files:        files,
		Requirements: string(req),
	})
	if err != nil {
		a.errorf("skill audit: %v", err)
		return &ExitError{Code: exitAudit}
	}

	if err := emitAuditReport(a.Stdout, rep, format, outputPath); err != nil {
		a.errorf("skill audit: %v", err)
		return &ExitError{Code: exitUsage}
	}
	if rep.IsBlocking() {
		return &ExitError{Code: exitRuntime}
	}
	return nil
}

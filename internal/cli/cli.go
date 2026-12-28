package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/shenghongio/kraken-llm/internal/config"
)

// 默认配置文件路径，用户可用--config覆盖
const defaultConfigPath = "config.yaml"

// Version 默认 dev - 编译期间可使用-ldflags 覆盖
var Version = "dev"

// 退出状态码：0 成功，1 运行失败（请求/网络/上游报错），2 用法或配置错误。
// 区分二者是为了让脚本能分辨[参数写错了]与[网络抖动，可以重试]。
const (
	exitOK      = 0
	exitRuntime = 1
	exitUsage   = 2
)

type App struct {
	Stdout, Stderr io.Writer
}

// New 构造默认App ,绑定标准输出与标准错误
func New() *App {
	return &App{Stdout: os.Stdout, Stderr: os.Stderr}
}

// Run 解析参数，并且执行命令，返回进程退出码。
// 退出码作为返回值而不是在内部 os.Exit，是为了让调用方都能控制终止时机。
func (a *App) Run(args []string) int {
	if len(args) == 0 {
		a.usage()
		return exitUsage
	}
	switch args[0] {
	case "ask":
		return a.runAsk(args[1:])
	case "chat":
		return a.runChat(args[1:])
	case "models":
		return a.runModels(args[1:])
	case "version":
		return a.runVersion(args[1:])
	case "help", "-h", "--help":
		a.usage()
		return exitOK
	default:
		a.errorf("unknown command: %s", args[0])
		a.usage()
		return exitUsage
	}
}

// usage 输出命令总览。已实现 ask / chat / models / version / help。
func (a *App) usage() {
	fmt.Fprintf(a.Stdout, `kraken - unified CLI for LLM providers

Usage:
  kraken ask [flags] <prompt>
  kraken chat [flags]
  kraken models [flags]
  kraken version
  kraken help

Flags for ask:
  -c, --config string   path to config file (default: config.yaml)
  -m, --model string    model name defined in config (default: config default_model)
  -s, --system string   system instruction prepended to the conversation
  --stream              stream the reply token by token
  -v, --verbose         print request observability to Stderr

Flags for chat:
  -c, --config string   path to config file (default: config.yaml)
  -m, --model string    model name defined in config (default: config default_model)
  --session string      resume an existing session by id
  -v, --verbose         print request observability to Stderr
`)
}

// errorf 统一错误输出格式，便于分辨是程序报错而非模型回复。
// 调用方自带子命令与错误类别（如 "ask: config: ..."），
// 这里只补程序名前缀，避免格式串拼接导致词与词粘连。
func (a *App) errorf(format string, args ...any) {
	fmt.Fprintf(a.Stderr, "kraken: "+format+"\n", args...)
}

// 输出版本号与构建信息
func (a *App) runVersion(args []string) int {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	fmt.Fprintf(a.Stdout, "kraken: %s\n", Version)
	return exitOK
}

// runModels 列出配置中的模型，* 标记的是默认模型。
func (a *App) runModels(args []string) int {
	fs := flag.NewFlagSet("models", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	configPath := fs.String("config", defaultConfigPath, "path to config file")
	fs.StringVar(configPath, "c", defaultConfigPath, "path to config file (shorthand for --config)")

	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	cfg, err := config.LoadConfig(*configPath)
	if err != nil {
		// 类别前缀由 config 包自带，这里不能再加。
		a.errorf("models: %v", err)
		return exitUsage
	}
	for _, m := range cfg.Models {
		marker := "  "
		if m.Name == cfg.DefaultModel {
			marker = "* "
		}
		fmt.Fprintf(a.Stdout, "%s%-24s %s\n", marker, m.Name, m.Provider)
	}
	return exitOK
}

// runAsk 执行一次性问答，
func (a *App) runAsk(args []string) int {
	fs := flag.NewFlagSet("ask", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	configPath := fs.String("config", defaultConfigPath, "path to config file")
	modelName := fs.String("m", "", "model name from config")
	system := fs.String("system", "", "system instruction prepended to the conversation")
	verbose := fs.Bool("v", false, "print request observability to Stderr")
	stream := fs.Bool("stream", false, "stream the reply token by token")
	// 同时注册长选项短选项。两处默认值必须一致：
	// flag.StringVar 会把默认值写回变量，默认值为空会覆盖掉上面的默认路径。
	fs.StringVar(configPath, "c", defaultConfigPath, "shorthand for -config")
	fs.StringVar(modelName, "model", "", "shorthand for -m")
	fs.StringVar(system, "s", "", "shorthand for -system")

	if err := fs.Parse(args); err != nil {
		//flag 已经自己打印了错误与用法，这里不再重复
		return exitUsage
	}

	// 提示词由剩余参数拼成，允许不加引号直接写成多个词
	prompt := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if prompt == "" {
		a.errorf("ask: prompt is required")
		return exitUsage
	}
	// 业务编排交给Application层，准备会话(配置/模型/Provider/请求)
	// Application 复用App的输出流，测试注入的buffer 依旧生效
	app := &Application{
		Stdout: a.Stdout,
		Stderr: a.Stderr,
	}
	s, err := app.Prepare(*configPath, *modelName, *system, prompt, *stream, *verbose)
	if err != nil {
		a.errorf("ask: %v", err)
		return exitUsage
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return app.Run(ctx, s, *stream)
}

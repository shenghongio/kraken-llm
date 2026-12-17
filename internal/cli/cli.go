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
	"github.com/shenghongio/kraken-llm/internal/model"
	"github.com/shenghongio/kraken-llm/internal/provider"
	"github.com/shenghongio/kraken-llm/internal/provider/openai"
)

// 默认配置文件路径，用户可用--config覆盖
const defaultConfigPath = "config.yaml"

// 退出状态码：0 成功，1 运行失败（请求/网络/上游报错），2 用法或配置错误。
// 区分二者是为了让脚本能分辨「参数写错了」与「网络抖动，可以重试」。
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

// Run 解析参数，并且执行命令，返回进程退出码
// 退出码作为返回值而不是在内部os.Exit，是为了让调用方都能控制终止时机
func (a *App) Run(args []string) int {
	if len(args) == 0 {
		a.usage()
		return exitUsage
	}
	switch args[0] {
	case "ask":
		return a.runAsk(args[1:])
	case "models":
		return a.runModels(args[1:])
	case "help", "-h", "--help":
		a.usage()
		return exitOK
	default:
		a.errorf("unknown command: %s", args[0])
		a.usage()
		return exitUsage
	}
}

// usage 输出命令总览，v0.1只有ask 与models,其余命令后续在封装
func (a *App) usage() {
	fmt.Fprintf(a.Stdout, `kraken - unified CLI for LLM providers

Usage:
  kraken ask [flags] <prompt>
  kraken models [flags]
  kraken help

Flags for ask:
  -m, --model string    model name defined in config (default: config default_model)
  -s, --system string   system instruction prepended to the conversation
  -v, --verbose         print token usage to Stderr
`)
}

// errorf 统一错误输出格式，便于分辨是程序报错而非模型回复
func (a *App) errorf(format string, args ...any) {
	fmt.Fprintf(a.Stderr, "kraken llm"+format+"\n", args...)
}

// runAsk 执行一次性问答，
func (a *App) runAsk(args []string) int {
	fs := flag.NewFlagSet("ask", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	configPath := fs.String("config", defaultConfigPath, "path to config file")
	modelName := fs.String("m", "", "model name from config")
	system := fs.String("system", "", "system instruction prepended to the conversation")
	verbose := fs.Bool("v", false, "print token usage to Stderr")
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
	cfg, err := config.LoadConfig(*configPath)
	if err != nil {
		// 配置错误属于用法问题，退出码 2
		a.errorf("ask: %v", err)
		return exitUsage
	}
	models := model.FromConfig(cfg.Models)

	// 未指定模型时使用配置里的default_model。指定了但是不在配置中则直接报错，而不是回到default默认模型
	name := *modelName
	if name == "" {
		name = cfg.DefaultModel
	}
	resolve, err := model.Resolve(name, models)
	if err != nil {
		a.errorf("ask: %v", err)
		return exitUsage
	}
	key, err := cfg.ProviderAPIKey(resolve.Provider)
	if err != nil {
		a.errorf("ask: %v", err)
		return exitUsage
	}
	providerClient, err := newProvider(cfg, resolve, key)
	if err != nil {
		a.errorf("ask: %v", err)
		return exitUsage
	}
	// ctr+c 优雅终端，把信号传递到context，在途http 请求被取消
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	resp, err := providerClient.Generate(ctx, &provider.Request{
		Messages:          []provider.Message{{Role: provider.RoleUser, Content: prompt}},
		MaxTokens:         cfg.MaxTokens(),
		SystemInstruction: *system,
	})
	if err != nil {
		// 上下文被取消时给出更友好的提示，而不是打印一段 http: context canceled
		if ctx.Err() != nil {
			a.errorf("ask: canceled %v", err)
			return exitRuntime
		}
		a.errorf("ask: %v", err)
		return exitRuntime
	}
	fmt.Fprintln(a.Stdout, resp.Text)
	if *verbose {
		fmt.Fprintf(a.Stderr, "model=%s input=%d output=%d total=%d\n",
			resolve.Name, resp.Usage.InputTokens, resp.Usage.OutputTokens, resp.Usage.TotalTokens)
	}
	return exitOK
}

// newProvider 按模型声明的 provider 名构造客户端。目前只实现 OpenAI 兼容协议，
// openai 与 ark 共用同一份实现，差异仅在于 base_url 与密钥来源。
// 其他 provider 先明确报错，而不是让用户以为已支持。
func newProvider(cfg *config.Config, m *model.Model, apiKey string) (provider.Provider, error) {
	switch m.Provider {
	case "openai", "ark":
		pc := cfg.Providers[m.Provider]
		return openai.New(apiKey, m.Name, pc.BaseURL, cfg.Timeout()), nil
	default:
		return nil, fmt.Errorf("provider %q is not implemented yet", m.Provider)
	}
}

// runModel 列出配置中的模型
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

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
	"time"

	"github.com/shenghongio/kraken-llm/internal/config"
	"github.com/shenghongio/kraken-llm/internal/model"
	"github.com/shenghongio/kraken-llm/internal/provider"
	"github.com/shenghongio/kraken-llm/internal/provider/gemini"
	"github.com/shenghongio/kraken-llm/internal/provider/openai"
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

// usage 输出命令总览。已实现 ask / models / version / help，
// 其余子命令（chat 等）按版本路线图后续再封装。
func (a *App) usage() {
	fmt.Fprintf(a.Stdout, `kraken - unified CLI for LLM providers

Usage:
  kraken ask [flags] <prompt>
  kraken models [flags]
  kraken version
  kraken help

Flags for ask:
  -c, --config string   path to config file (default: config.yaml)
  -m, --model string    model name defined in config (default: config default_model)
  -s, --system string   system instruction prepended to the conversation
  --stream              stream the reply token by token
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
	cfg, err := config.LoadConfig(*configPath)
	if err != nil {
		// config 与 model 包的错误文本已自带 "config:" 类别前缀，
		// 这里不能再加，否则出现 "ask: config: config: ..." 双前缀
		a.errorf("ask: %v", err)
		return exitUsage
	}
	if err := model.LoadCapabilities(cfg.Capabilities); err != nil {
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
	// 发送前拦截明确不支持的参数，避免发出必然失败的请求:unknown放行
	if err := validateCapabilities(model.Lookup(resolve.Capabilities), resolve, *system != "", *stream); err != nil {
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
		a.errorf("ask: provider: %v", err)
		return exitUsage
	}
	// ctr+c 优雅终端，把信号传递到context，在途http 请求被取消
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	maxTokens := cfg.MaxTokens()
	if resolve.MaxTokens != nil {
		maxTokens = *resolve.MaxTokens
	}
	var temperature float64
	if resolve.Temperature != nil {
		temperature = *resolve.Temperature
	}
	var topP float64
	if resolve.TopP != nil {
		topP = *resolve.TopP
	}
	var topK int
	if resolve.TopK != nil {
		topK = *resolve.TopK
	}
	rep := &provider.Request{
		Messages:          []provider.Message{{Role: provider.RoleUser, Content: prompt}},
		MaxTokens:         maxTokens,
		SystemInstruction: *system,
		Temperature:       temperature,
		TopP:              topP,
		TopK:              topK,
		Params:            resolve.Params,
	}
	// 单轮观测记录在CLI 层创建，provider 不参与计时
	// Verbose 在这里注入一次，后续不再重复传递
	rec := &requestRecord{
		Provider: resolve.Provider,
		Model:    resolve.Name,
		Start:    time.Now(),
		Verbose:  *verbose,
	}

	// 要求流式时必须真正支持流式，否则明确报错
	// 而不是静默退化成非流式以为在逐字输出
	if *stream {
		streamer, ok := providerClient.(provider.StreamingProvider)
		if !ok {
			a.errorf("ask: provider %q does not support streaming", resolve.Provider)
			return exitUsage
		}
		return a.runStream(ctx, streamer, rep, rec)
	}

	resp, err := providerClient.Generate(ctx, rep)
	if err != nil {
		// 上下文被取消时给出简短提示，不再重复打印 err 里同样的 "context canceled"
		if ctx.Err() != nil {
			a.errorf("ask: canceled")
			rec.finish(statusCancelled, time.Now()).printIfVerbose(a.Stderr)
			return exitRuntime
		}
		a.errorf("ask: provider: %v", err)
		rec.finish(statusError, time.Now()).printIfVerbose(a.Stderr)
		return exitRuntime
	}
	fmt.Fprintln(a.Stdout, resp.Text)

	// 非流式同样检查结束原因，避免拿到被截断的回答却误以为完整
	if isTruncated(resp.FinishReason) {
		a.errorf("ask: warn: 回复未正常结束 (finishReason=%s)，可能被截断", resp.FinishReason)
	}

	// 用量诊断信息，只写stderr,避免污染可管道输出的stdout
	rec.Usage = &UsageView{
		InputTokens:  resp.Usage.InputTokens,
		OutputTokens: resp.Usage.OutputTokens,
		TotalTokens:  resp.Usage.TotalTokens,
	}
	rec.finish(statusOK, time.Now()).printIfVerbose(a.Stderr)
	return exitOK
}

// isTruncated 判断结束原因是否表示回答可能不完整。
// 空值视为上游未提供，不做判断；STOP（忽略大小写）视为正常结束。
// 其余取值（如 length、MAX_TOKENS）一律视为可能被截断。
func isTruncated(finishReason string) bool {
	if finishReason == "" {
		return false
	}
	return strings.ToUpper(finishReason) != "STOP"
}

// validateCapabilities 对一组已使用参数做本地能力校验（§4.3-5）。
// 只校验「用户显式使用」的参数，避免默认值误伤：
//   - systemSet：用户是否通过 -s 指定了系统指令
//   - stream：用户是否要求流式输出
// unknown 一律放行——注册表初始为空，未知是常态而非「不支持」；
// 只有明确 unsupported 才拦截，并给出清晰错误（§4.3-6）。
// caps 为 nil 时视为全部 unknown，直接放行。

func validateCapabilities(caps *model.Capabilities, m *model.Model, systemSet, stream bool) error {
	if caps == nil {
		return nil
	}
	if systemSet && caps.Supported(model.ParamSystemInstruction) == model.CapUnsupported {
		return fmt.Errorf("model %q does not support system instruction", m.Name)
	}
	if stream && caps.Supported(model.ParamStream) == model.CapUnsupported {
		return fmt.Errorf("model %q does not support streaming", m.Name)
	}
	if m.Temperature != nil && caps.Supported(model.ParamTemperature) == model.CapUnsupported {
		return fmt.Errorf("model %q does not support temperature", m.Name)
	}
	if m.MaxTokens != nil && caps.Supported(model.ParamMaxTokens) == model.CapUnsupported {
		return fmt.Errorf("model %q does not support max_tokens", m.Name)
	}
	if m.TopP != nil && caps.Supported(model.ParamTopP) == model.CapUnsupported {
		return fmt.Errorf("model %q does not support top_p", m.Name)
	}
	if m.TopK != nil && caps.Supported(model.ParamTopK) == model.CapUnsupported {
		return fmt.Errorf("model %q does not support top_k", m.Name)
	}
	for k, v := range m.Params {
		if err := caps.Validate(k, v); err != nil {
			return fmt.Errorf("model %q: %w", m.Name, err)
		}
	}
	return nil
}

// newProvider 按模型声明的 provider 名构造客户端。
// openai 与 ark 共用 OpenAI 兼容实现，差异仅在于 base_url 与密钥来源；
// gemini 使用 Google 原生协议，单独一个包。
// 其他 provider 先明确报错，而不是让用户以为已支持。
//
// 注意：传给 Provider 的是 m.ModelID（API Model ID），不是 m.Name（别名）。
// 回退逻辑已在 model.FromConfig 完成，Provider 与调用方都无需感知。
func newProvider(cfg *config.Config, m *model.Model, apiKey string) (provider.Provider, error) {
	pc := cfg.Providers[m.Provider]
	switch m.Provider {
	case "openai", "ark":
		return openai.New(apiKey, m.ModelID, pc.BaseURL, cfg.Timeout()), nil
	case "gemini":
		return gemini.New(apiKey, m.ModelID, pc.BaseURL, cfg.Timeout()), nil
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
		// 同上，类别前缀由 config 包自带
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

// runStream 逐段接受并实施输出，避免等完整响应
// 文本写 stdout,诊断写stderr，报错与非流式一致的分流约定
// 管道与重定向拿到的仍然是纯回复内容
func (a *App) runStream(ctx context.Context, sp provider.StreamingProvider, req *provider.Request, rec *requestRecord) int {
	stream, err := sp.OpenStream(ctx, req)
	if err != nil {
		if ctx.Err() != nil {
			a.errorf("ask: canceled")
			rec.finish(statusCancelled, time.Now()).printIfVerbose(a.Stderr)
			return exitRuntime
		}
		a.errorf("ask: provider: %v", err)
		rec.finish(statusError, time.Now()).printIfVerbose(a.Stderr)
		return exitRuntime
	}

	// 无论正常结束还是中途失败都必须释放连接
	// 否则响应体未关闭会导致连接泄漏
	defer func() {
		if cerr := stream.Close(); cerr != nil {
			a.errorf("ask: warn: failed to close stream: %v", cerr)
		}
	}()
	var (
		usage        *provider.Usage
		finishReason string
	)
	for {
		recv, err := stream.Recv()
		// io.EOF 表示上游正常发完，不再视为错误
		if err == io.EOF {
			break
		}
		if err != nil {
			// ctr+c 与超时都会走到这里，给出可读提示而非原始 net错误
			if ctx.Err() != nil {
				// 正文可能停在半句，补一个换行避免后续提示粘在尾部
				fmt.Fprintln(a.Stdout)
				a.errorf("ask: canceled")
				rec.finish(statusCancelled, time.Now()).printIfVerbose(a.Stderr)
				return exitRuntime
			}
			a.errorf("ask: provider: %v", err)
			rec.finish(statusError, time.Now()).printIfVerbose(a.Stderr)
			return exitRuntime
		}
		// 增量文本直接写出，不额外增加换行，否则文字会被拆成多行
		if recv.Text != "" {
			fmt.Fprint(a.Stdout, recv.Text)
			// 首段非空文本到达时记录，TTFT，用独立布尔保证只记录一次
			rec.markFirstText(time.Now())
		}
		if recv.FinishReason != "" {
			finishReason = recv.FinishReason
		}
		if recv.Usage != nil {
			usage = recv.Usage
		}
	}
	// 流结束后补一个换行，让终端提示符回到下一行
	fmt.Fprintln(a.Stdout)

	// 结束原因非正常值时提示，避免误以为拿到半截回答却以为已说完
	// STOP（忽略大小写）视为正常结束，其余取值视为可能被截断
	if isTruncated(finishReason) {
		a.errorf("ask: warn: 回复未正常结束 (finishReason=%s)，可能被截断", finishReason)
	}

	// 用量属于诊断信息，只写stderr ,避免污染管道输出时的stdout
	if usage != nil {
		rec.Usage = &UsageView{
			InputTokens:  usage.InputTokens,
			OutputTokens: usage.OutputTokens,
			TotalTokens:  usage.TotalTokens,
		}
	}
	rec.finish(statusOK, time.Now()).printIfVerbose(a.Stderr)
	return exitOK
}

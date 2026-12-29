package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/shenghongio/kraken-llm/internal/config"
	"github.com/shenghongio/kraken-llm/internal/model"
	"github.com/shenghongio/kraken-llm/internal/provider"
	"github.com/shenghongio/kraken-llm/internal/provider/gemini"
	"github.com/shenghongio/kraken-llm/internal/provider/openai"
)

// session 是一次已就绪的会话：Provider、请求体、观测记录均已构造完成，
// 执行阶段只需调用 Generate / OpenStream，无需再关心配置与校验。
// V0.5 的 chat 多轮循环会在同一个 session 上反复追加消息并再次执行，
// 因此把「准备」与「执行」分离是 chat 复用的前置条件。
type session struct {
	client  provider.Provider
	resolve *model.Model
	// models 是配置里的全部可用模型，供 /model 无参数时列出可选项，
	// 避免用户切换模型时还要去翻配置文件里的 name。
	models  []model.Model
	request *provider.Request
	rec     *requestRecord
}

// Application 是 CLI 之上的业务编排层，承担会话准备与执行。
// CLI 层（App）只负责 flag 解析与子命令分发，不直接操作 config/model/provider，
// 使 V0.5 的 chat 循环能复用同一套准备/执行逻辑，而不是复制一份。
type Application struct {
	Stdout io.Writer
	Stderr io.Writer
	// verbose 由 Prepare 注入一次，后续日志与观测共用，避免逐层透传。
	verbose bool
}

// NewApplication 构造默认 Application，绑定标准输出与标准错误。
func NewApplication() *Application {
	return &Application{Stdout: os.Stdout, Stderr: os.Stderr}
}

// errorf 统一错误输出格式，与 App.errorf 一致（程序名前缀 + 换行）。
// 调用方自带子命令与错误类别前缀，这里只补 "krai: "。
func (ap *Application) errorf(format string, args ...any) {
	fmt.Fprintf(ap.Stderr, "krai: "+format+"\n", args...)
}

// logf 输出诊断日志到 stderr，仅在 verbose 模式生效。
// 遵守「stdout 纯净、诊断走 stderr」的既有约定，避免污染可管道输出的内容。
func (ap *Application) logf(format string, args ...any) {
	if !ap.verbose {
		return
	}
	fmt.Fprintf(ap.Stderr, "krai: "+format+"\n", args...)
}

// prepareSession 完成会话准备的公共部分：加载配置 → 加载能力 → 解析模型 →
// 发送前校验 → 取密钥 → 构造 Provider → 组装请求 → 创建观测记录。
// messages 为初始消息列表：ask 传单条 user，chat 传 nil（历史由 ChatTurn 逐轮追加）。
// stream 用于能力校验：ask 透传用户选择，chat 固定 true（多轮必须流式）。
// 返回的 error 属于「用法/配置错误」，调用方应映射为 exitUsage。
func (ap *Application) prepareSession(cfgPath, modelName, system string, messages []provider.Message, stream, verbose bool) (*session, error) {
	ap.verbose = verbose

	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		// config 与 model 包的错误文本已自带类别前缀，这里不能再加。
		return nil, err
	}
	ap.logf("config loaded (%d models, default=%s)", len(cfg.Models), cfg.DefaultModel)

	if err := model.LoadCapabilities(cfg.Capabilities); err != nil {
		return nil, err
	}
	models := model.FromConfig(cfg.Models)

	// 未指定模型时使用配置里的 default_model；指定了但不存在则报错，不回退默认。
	name := modelName
	if name == "" {
		name = cfg.DefaultModel
	}
	resolve, err := model.Resolve(name, models)
	if err != nil {
		return nil, err
	}
	ap.logf("resolved model %q (provider=%s, api_model=%s)", resolve.Name, resolve.Provider, resolve.ModelID)

	// 发送前拦截明确不支持的参数，避免发出必然失败的请求；unknown 放行。
	if err := validateCapabilities(model.Lookup(resolve.Capabilities), resolve, system != "", stream); err != nil {
		return nil, err
	}

	key, err := cfg.ProviderAPIKey(resolve.Provider)
	if err != nil {
		return nil, err
	}
	client, err := newProvider(cfg, resolve, key)
	if err != nil {
		return nil, err
	}
	ap.logf("provider %q ready", resolve.Provider)

	// 采样参数取模型级覆盖，未覆盖时回落全局配置。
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

	request := &provider.Request{
		Messages:          messages,
		MaxTokens:         maxTokens,
		SystemInstruction: system,
		Temperature:       temperature,
		TopP:              topP,
		TopK:              topK,
		Params:            resolve.Params,
	}

	// 单轮观测记录在 Application 层创建，provider 不参与计时。
	rec := &requestRecord{
		Provider: resolve.Provider,
		Model:    resolve.Name,
		Start:    time.Now(),
		Verbose:  verbose,
	}

	return &session{client: client, resolve: resolve, models: models, request: request, rec: rec}, nil
}

// Prepare 准备一次单轮 ask：复用 prepareSession，并追加单条 user 消息。
func (ap *Application) Prepare(cfgPath, modelName, system, prompt string, stream, verbose bool) (*session, error) {
	return ap.prepareSession(cfgPath, modelName, system, []provider.Message{{Role: provider.RoleUser, Content: prompt}}, stream, verbose)
}

// PrepareChat 准备一个多轮会话（初始历史为空），供 chat 命令复用。
// 与 Prepare 的区别：不追加 user 消息；多轮必须流式，故能力校验固定 stream=true。
func (ap *Application) PrepareChat(cfgPath, modelName, system string, verbose bool) (*session, error) {
	return ap.prepareSession(cfgPath, modelName, system, nil, true, verbose)
}

// Run 执行一个已就绪的会话，返回进程退出码。
// stream 为真时走流式路径（要求 Provider 实现 StreamingProvider），
// 否则走一次性 Generate。观测与截断提示在本层统一收敛。
func (ap *Application) Run(ctx context.Context, s *session, stream bool) int {
	// 要求流式时必须真正支持流式，否则明确报错，而不是静默退化成非流式。
	if stream {
		streamer, ok := s.client.(provider.StreamingProvider)
		if !ok {
			ap.errorf("ask: provider %q does not support streaming", s.resolve.Provider)
			return exitUsage
		}
		ap.logf("ask: streaming via %q", s.resolve.Provider)
		return ap.runStream(ctx, streamer, s.request, s.rec)
	}
	ap.logf("ask: non-streaming via %q", s.resolve.Provider)

	resp, err := s.client.Generate(ctx, s.request)
	if err != nil {
		// 上下文被取消时给出简短提示，不再重复打印 err 里的 "context canceled"。
		if ctx.Err() != nil {
			ap.errorf("ask: canceled")
			s.rec.finish(statusCanceled, time.Now()).printIfVerbose(ap.Stderr)
			return exitRuntime
		}
		ap.errorf("ask: provider: %v", err)
		s.rec.finish(statusError, time.Now()).printIfVerbose(ap.Stderr)
		return exitRuntime
	}
	fmt.Fprintln(ap.Stdout, resp.Text)

	// 非流式同样检查结束原因，避免拿到被截断的回答却误以为完整。
	if isTruncated(resp.FinishReason) {
		ap.errorf("ask: warn: 回复未正常结束 (finishReason=%s)，可能被截断", resp.FinishReason)
	}

	// 用量属于诊断信息，只写 stderr，避免污染 stdout。
	s.rec.Usage = &UsageView{
		InputTokens:  resp.Usage.InputTokens,
		OutputTokens: resp.Usage.OutputTokens,
		TotalTokens:  resp.Usage.TotalTokens,
	}
	s.rec.finish(statusOK, time.Now()).printIfVerbose(ap.Stderr)
	return exitOK
}

// streamRecv 消费一个已经打开的流，吧增量文本写入stdout并积累全文返回，
// 不负责 OpenStream与close,连接声明周期由调用方管理(defer Close)
// rec 用于TTFT计时，返回assistant全文，结束原因，用量,
// 出错时返回已累积的文本+error: io.EOF 视为正常结束，不作为 error 返回
func (ap *Application) streamRecv(stream provider.Stream, rec *requestRecord) (text, finishReason string, usage *provider.Usage, err error) {
	var b strings.Builder
	// 着色只影响 stdout 显示；b 仍累积纯文本用于回填历史，不含 ANSI。
	renderer := newMarkdownRenderer(ap.Stdout)
	defer renderer.Close()
	for {
		recv, err := stream.Recv()
		// io.EOF表示上游已发完，不再视为错误
		if err == io.EOF {
			break
		}
		if err != nil {
			return b.String(), finishReason, usage, err
		}
		// 增量文本直接写出,不再额外增加换行，否则文字会被拆分成多行
		if recv.Text != "" {
			renderer.Write([]byte(recv.Text))
			b.WriteString(recv.Text)
			// 首段非空为本到达时记录TTFT,markFirstText 内部保证只记录一次即可
			rec.markFirstText(time.Now())
		}
		if recv.FinishReason != "" {
			finishReason = recv.FinishReason
		}
		if recv.Usage != nil {
			usage = recv.Usage
		}
	}
	return b.String(), finishReason, usage, nil
}

// runStream 逐段接收并即时输出，避免等待完整响应。
// 文本写 stdout，诊断写 stderr，与 Run 的非流式路径保持一致的分流约定。
func (ap *Application) runStream(ctx context.Context, sp provider.StreamingProvider, req *provider.Request, rec *requestRecord) int {
	stream, err := sp.OpenStream(ctx, req)
	if err != nil {
		if ctx.Err() != nil {
			ap.errorf("ask: canceled")
			rec.finish(statusCanceled, time.Now()).printIfVerbose(ap.Stderr)
			return exitRuntime
		}
		ap.errorf("ask: provider: %v", err)
		rec.finish(statusError, time.Now()).printIfVerbose(ap.Stderr)
		return exitRuntime
	}

	// 无论正常结束还是中途失败都必须释放连接，否则响应体未关闭会导致连接泄漏。
	defer func() {
		if cerr := stream.Close(); cerr != nil {
			ap.errorf("ask: warn: failed to close stream: %v", cerr)
		}
	}()

	// ask 已经即时输出，不需要在累积的全文，用_,忽略
	_, finishReason, usage, err := ap.streamRecv(stream, rec)
	if err != nil {
		// ctrl+c 和请求超时都会走这里,给出刻度提示，而非原始net错误
		if ctx.Err() != nil {
			// 正文可能停在半句，补一个换行避免后续提示粘在尾部
			fmt.Fprintln(ap.Stdout)
			ap.errorf("ask: canceled")
			rec.finish(statusCanceled, time.Now()).printIfVerbose(ap.Stderr)
			return exitRuntime
		}
		ap.errorf("ask: provider: %v", err)
		rec.finish(statusError, time.Now()).printIfVerbose(ap.Stderr)
		return exitRuntime
	}
	// 流结束后补一个换行，让终端提示符回到下一行
	fmt.Fprintln(ap.Stdout)

	// 结束原因非正常值时提示，避免误以为拿到半截回答却以为已说完。
	if isTruncated(finishReason) {
		ap.errorf("ask: warn: 回复未正常结束 (finishReason=%s)，可能被截断", finishReason)
	}

	// 用量属于诊断信息，只写 stderr，避免污染管道输出时的 stdout。
	if usage != nil {
		rec.Usage = &UsageView{
			InputTokens:  usage.InputTokens,
			OutputTokens: usage.OutputTokens,
			TotalTokens:  usage.TotalTokens,
		}
	}
	rec.FinishReason = finishReason
	rec.finish(statusOK, time.Now()).printIfVerbose(ap.Stderr)
	return exitOK
}

// ChatTurn 执行一轮对话：把 user 文本追加进历史，流式输出并返回 assistant 全文，
// 成功时把 assistant 全文追加回历史，下一轮自动携带完整上下文。
// 失败（含取消）时回滚本轮刚追加的 user 消息，保证历史始终 user/assistant 配对。
// 返回 error 表示本轮未成功完成，调用方据此决定重试或退出。
func (ap *Application) ChatTurn(ctx context.Context, s *session, userText string) (string, error) {
	s.request.Messages = append(s.request.Messages, provider.Message{Role: provider.RoleUser, Content: userText})
	// 失败回滚：任何错误路径都要撤掉刚追加的 user 消息。
	rollback := func() {
		if len(s.request.Messages) > 0 {
			s.request.Messages = s.request.Messages[:len(s.request.Messages)-1]
		}
	}
	streamer, ok := s.client.(provider.StreamingProvider)
	if !ok {
		rollback()
		return "", fmt.Errorf("provider %q does not support streaming", s.resolve.Provider)
	}
	// 每轮一条独立观测记录，与 ask 单轮同构，复用同一统计行格式。
	rec := &requestRecord{
		Provider: s.resolve.Provider,
		Model:    s.resolve.Name,
		Start:    time.Now(),
		Verbose:  ap.verbose,
	}

	stream, err := streamer.OpenStream(ctx, s.request)
	if err != nil {
		rollback()
		if ctx.Err() != nil {
			return "", err
		}
		ap.errorf("chat: provider: %v", err)
		rec.finish(statusError, time.Now()).printIfVerbose(ap.Stderr)
		return "", err
	}
	defer func() {
		if cerr := stream.Close(); cerr != nil {
			ap.errorf("chat: warn: failed to close stream: %v", cerr)
		}
	}()

	text, finishReason, usage, err := ap.streamRecv(stream, rec)
	if err != nil {
		rollback()
		if ctx.Err() != nil {
			fmt.Fprintln(ap.Stdout)
			ap.errorf("chat: canceled")
			rec.finish(statusCanceled, time.Now()).printIfVerbose(ap.Stderr)
			return text, err
		}
		ap.errorf("chat: provider: %v", err)
		rec.finish(statusError, time.Now()).printIfVerbose(ap.Stderr)
		return text, err
	}
	fmt.Fprintln(ap.Stdout)

	// 与 ask 的提示不同：chat 截断后可「续写」，因此文案引导用户继续，而非只报「截断」。
	if isTruncated(finishReason) {
		ap.errorf("chat: warn: 回复未正常结束 (finishReason=%s)，可输入「继续」续写", finishReason)
	}
	if usage != nil {
		rec.Usage = &UsageView{
			InputTokens:  usage.InputTokens,
			OutputTokens: usage.OutputTokens,
			TotalTokens:  usage.TotalTokens,
		}
	}
	rec.FinishReason = finishReason
	rec.finish(statusOK, time.Now()).printIfVerbose(ap.Stderr)

	// 追加 assistant 全文进历史，下一轮自动带上完整上下文。
	s.request.Messages = append(s.request.Messages, provider.Message{Role: provider.RoleAssistant, Content: text})
	return text, nil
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

// validateCapabilities 对一组已使用参数做本地能力校验。
// 只校验「用户显式使用」的参数，避免默认值误伤：
//   - systemSet：用户是否通过 -s 指定了系统指令
//   - stream：用户是否要求流式输出
//
// unknown 一律放行——注册表初始为空，未知是常态而非「不支持」；
// 只有明确 unsupported 才拦截，并给出清晰错误。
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

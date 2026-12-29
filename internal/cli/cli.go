package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// 默认配置文件路径，用户可用 --config 覆盖。
const defaultConfigPath = "config.yaml"

// Version 默认 dev - 编译期间可使用 -ldflags 覆盖。
var Version = "dev"

// 退出状态码：
//
//	0 成功（audit 中表示未发现阻塞问题，不代表审计完全通过）
//	1 运行失败（请求/网络/上游报错）；audit 中表示存在 missing/conflict 阻塞发现
//	2 用法或配置错误（参数写错、skill 不存在、输入不可读等）
//	3 audit 执行失败（模型调用失败、输出解析失败、审计执行失败）
//
// 区分这些是为了让脚本能分辨[参数写错了]与[网络抖动可重试]与[审计本身失败]。
const (
	exitOK      = 0
	exitRuntime = 1
	exitUsage   = 2
	exitAudit   = 3
)

// ExitError 携带进程退出码，由命令回调 RunE 返回，Run 统一提取后转成返回值。
// 业务命令不得直接调用 os.Exit，只能通过返回 ExitError 表达退出意图。
type ExitError struct {
	Code int
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("exit code %d", e.Code)
}

type App struct {
	Stdout, Stderr io.Writer
}

// New 构造默认 App，绑定标准输出与标准错误。
func New() *App {
	return &App{Stdout: os.Stdout, Stderr: os.Stderr}
}

// Run 构建 Cobra 命令树并执行，返回进程退出码。
// 无参数时 Cobra 自动显示帮助并返回 0；未知命令、参数错误返回 2；
// 业务命令通过返回 ExitError 声明 exitRuntime(1) 或 exitAudit(3)。
func (a *App) Run(args []string) int {
	root := a.buildRootCmd()
	root.SetOut(a.Stdout)
	root.SetErr(a.Stderr)
	// 保证 SetArgs 收到非 nil slice，避免 Cobra 回落到 os.Args。
	if args == nil {
		args = []string{}
	}
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		var ee *ExitError
		if errors.As(err, &ee) {
			return ee.Code
		}
		// 未知命令、未知 flag 等 Cobra/pflag 层错误统一归为用法错误。
		a.errorf("%v", err)
		return exitUsage
	}
	return exitOK
}

// errorf 统一错误输出格式，便于分辨是程序报错而非模型回复。
// 调用方自带子命令与错误类别（如 "ask: config: ..."），
// 这里只补程序名前缀，避免格式串拼接导致词与词粘连。
func (a *App) errorf(format string, args ...any) {
	fmt.Fprintf(a.Stderr, "krai: "+format+"\n", args...)
}

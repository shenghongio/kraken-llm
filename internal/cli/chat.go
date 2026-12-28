package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/shenghongio/kraken-llm/internal/provider"
)

// chatSession 是持久化到磁盘的会话快照，只保存可跨模型复用的可见文本历史，
// 不保存 Provider 私有结构（如隐藏推理块），保证切换模型后仍能正确重建上下文。
type chatSession struct {
	ID        string             `json:"id"`
	Model     string             `json:"model"`
	CreatedAt time.Time          `json:"created_at"`
	UpdatedAt time.Time          `json:"updated_at"`
	Messages  []provider.Message `json:"messages"`
}

// chatHelpText 是 /help 输出的命令说明。
const chatHelpText = `聊天命令：
  /help            显示本帮助
  /exit, /quit     退出会话
  /clear           清空当前对话上下文
  /model           显示当前模型
  /model <alias>   切换到指定模型（保留对话历史）
`

// runChat 执行交互式多轮对话：REPL 循环读取用户输入，逐轮调用 ChatTurn。
// 支持 /help /exit /clear /model 命令，每轮后把会话持久化到 ~/.kraken/sessions/<id>.json。
// Ctrl+C（SIGINT）取消当前请求并安全退出；Ctrl+D（EOF）正常退出。
func (a *App) runChat(args []string) int {
	fs := flag.NewFlagSet("chat", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	configPath := fs.String("config", defaultConfigPath, "path to config file (default: config.yaml)")
	modelName := fs.String("m", "", "model name from config")
	verbose := fs.Bool("v", false, "print request observability to Stderr")
	sessionID := fs.String("session", "", "resume an existing session by id")

	// 同时注册长选项和短选项，两处默认值必须一致：
	// flag.StringVar 会把默认值写回变量，默认值为空时会覆盖上面的默认路径。
	fs.StringVar(configPath, "c", defaultConfigPath, "shorthand for -config")
	fs.StringVar(modelName, "model", "", "shorthand for -m")

	if err := fs.Parse(args); err != nil {
		// flag 已经自己打印了错误与用法，这里不再重复。
		return exitUsage
	}

	app := &Application{
		Stdout: a.Stdout,
		Stderr: a.Stderr,
	}

	// 加载或新建会话快照。
	store := newSessionStore()
	sess, err := store.loadOrCreate(*sessionID, *modelName)
	if err != nil {
		a.errorf("chat: %v", err)
		return exitUsage
	}

	// 准备 Application 会话（空历史），再把快照里的历史回填。
	s, err := app.PrepareChat(*configPath, sess.Model, "", *verbose)
	if err != nil {
		a.errorf("chat: %v", err)
		return exitUsage
	}
	// 新建会话未传 -m 时 Model 为空，实际回落了 default_model。
	// 回填真实模型名，保证快照 model 字段非空，resume 时不随 default_model 变化漂移。
	if sess.Model == "" {
		sess.Model = s.resolve.Name
	}
	s.request.Messages = append(s.request.Messages, sess.Messages...)

	// SIGINT/SIGTERM 转成 context 取消：取消当前请求，循环里据此安全退出。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Fprint(a.Stderr, "> ")
		if !scanner.Scan() {
			// EOF（Ctrl+D），补换行后正常退出。
			fmt.Fprintln(a.Stdout)
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		// 以 / 开头的输入按命令处理，其余视为对话内容。
		if strings.HasPrefix(line, "/") {
			newS, quit := a.handleChatCommand(app, s, sess, line, *configPath, *verbose)
			if newS != nil {
				s = newS
			}
			if quit {
				break
			}
			// 命令可能修改了历史或模型，统一持久化。
			if err := store.save(sess); err != nil {
				a.errorf("chat: warn: failed to save session: %v", err)
			}
			continue
		}

		_, err := app.ChatTurn(ctx, s, line)
		if err != nil {
			if ctx.Err() != nil {
				break // 用户中断，退出循环
			}
			// 请求失败但进程继续，允许用户重试。
			continue
		}

		// 持久化：把内存历史写回快照（深拷贝，避免与后续 append 共享底层数组）。
		sess.Messages = append([]provider.Message(nil), s.request.Messages...)
		sess.UpdatedAt = time.Now()
		if err := store.save(sess); err != nil {
			a.errorf("chat: warn: failed to save session: %v", err)
		}
	}
	return exitOK
}

// handleChatCommand 处理 /help /exit /clear /model 命令。
// 返回新的 session 指针（/model 切换时替换，其余返回原指针）与是否退出。
func (a *App) handleChatCommand(app *Application, s *session, sess *chatSession, line, cfgPath string, verbose bool) (*session, bool) {
	fields := strings.Fields(line)
	switch fields[0] {
	case "/help":
		fmt.Fprint(a.Stdout, chatHelpText)
	case "/exit", "/quit":
		return s, true
	case "/clear":
		// 只清空内存与快照里的可见历史，不删除会话文件本身。
		s.request.Messages = nil
		sess.Messages = nil
		sess.UpdatedAt = time.Now()
		fmt.Fprintln(a.Stdout, "（会话上下文已清空）")
	case "/model":
		if len(fields) == 1 {
			fmt.Fprintf(a.Stdout, "当前模型: %s\n", s.resolve.Name)
			// 同时列出全部可用模型并标记当前项，切换时无需再翻配置里的 name。
			for _, m := range s.models {
				marker := "  "
				if m.Name == s.resolve.Name {
					marker = "* "
				}
				fmt.Fprintf(a.Stdout, "%s%-24s %s\n", marker, m.Name, m.Provider)
			}
			return s, false
		}
		// 切换模型：保留可见历史，按新模型重新组装 Provider 与请求。
		newS, err := app.PrepareChat(cfgPath, fields[1], "", verbose)
		if err != nil {
			a.errorf("chat: %v", err)
			return s, false
		}
		newS.request.Messages = s.request.Messages
		sess.Model = newS.resolve.Name
		sess.UpdatedAt = time.Now()
		fmt.Fprintf(a.Stdout, "已切换到模型: %s\n", newS.resolve.Name)
		return newS, false
	default:
		fmt.Fprintf(a.Stderr, "未知命令: %s（输入 /help 查看可用命令）\n", fields[0])
	}
	return s, false
}

// sessionStore 负责会话 JSON 文件的读写，目录固定在 ~/.kraken/sessions。
type sessionStore struct {
	dir string
}

// newSessionStore 创建指向 ~/.kraken/sessions 的存储。
// 取不到用户目录时回落到当前目录下的 .kraken/sessions，避免直接失败。
func newSessionStore() *sessionStore {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	return &sessionStore{dir: filepath.Join(home, ".kraken", "sessions")}
}

// loadOrCreate 按 id 加载已有会话；id 为空时新建一个。
// 加载失败（不存在/损坏）直接报错，让用户明确知道无法恢复，而不是静默新建。
func (st *sessionStore) loadOrCreate(id, model string) (*chatSession, error) {
	if id != "" {
		path := filepath.Join(st.dir, id+".json")
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("config: load session %s: %w", id, err)
		}
		var s chatSession
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, fmt.Errorf("config: parse session %s: %w", id, err)
		}
		return &s, nil
	}

	now := time.Now()
	return &chatSession{
		ID:        fmt.Sprintf("%d", now.UnixNano()),
		Model:     model,
		CreatedAt: now,
		UpdatedAt: now,
	}, nil
}

// save 把会话写入 <dir>/<id>.json，目录不存在时先创建。
func (st *sessionStore) save(s *chatSession) error {
	if err := os.MkdirAll(st.dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(st.dir, s.ID+".json"), b, 0o644)
}

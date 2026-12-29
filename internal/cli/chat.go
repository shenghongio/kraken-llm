package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/chzyer/readline"
	"github.com/spf13/cobra"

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
  /help                显示本帮助
  /exit, /quit         退出会话（裸 exit / quit 亦可）
  /clear               清空当前对话上下文
  /model               显示当前模型
  /model <alias>       切换到指定模型（保留对话历史）
  /session             列出历史会话
  /session new         新建一个会话
  /session switch <id> 切换到指定会话
  /session delete <id> 删除指定会话
`

// newChatCmd 构建 chat 命令：交互式多轮对话。
func (a *App) newChatCmd(configPath, modelName *string, verbose *bool) *cobra.Command {
	var sessionID string
	cmd := &cobra.Command{
		Use:   "chat",
		Short: "interactive multi-turn chat",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runChat(*configPath, *modelName, sessionID, *verbose)
		},
	}
	cmd.Flags().StringVar(&sessionID, "session", "", "resume an existing session by id")
	return cmd
}

// runChat 执行交互式多轮对话：REPL 循环读取用户输入，逐轮调用 ChatTurn。
// 支持 /help /exit /clear /model /session 命令，每轮后把会话持久化到 ~/.kraken/sessions/<id>.json。
// Ctrl+C（SIGINT）取消当前请求并安全退出；Ctrl+D（EOF）正常退出。
func (a *App) runChat(cfgPath, modelName, sessionID string, verbose bool) error {
	app := &Application{
		Stdout: a.Stdout,
		Stderr: a.Stderr,
	}

	// 加载或新建会话快照。
	store := newSessionStore()
	sess, err := store.loadOrCreate(sessionID, modelName)
	if err != nil {
		a.errorf("chat: %v", err)
		return &ExitError{Code: exitUsage}
	}

	// 准备 Application 会话（空历史），再把快照里的历史回填。
	s, err := app.PrepareChat(cfgPath, sess.Model, "", verbose)
	if err != nil {
		a.errorf("chat: %v", err)
		return &ExitError{Code: exitUsage}
	}
	// 新建会话未传 -m 时 Model 为空，实际回落了 default_model。
	// 回填真实模型名，保证快照 model 字段非空，resume 时不随 default_model 变化漂移。
	if sess.Model == "" {
		sess.Model = s.resolve.Name
	}
	s.request.Messages = append(s.request.Messages, sess.Messages...)

	// 用信号通道替代 NotifyContext：每次请求独立 ctx，
	// 请求中 Ctrl+C 只取消当前请求、留在会话，而非退出整个 chat。
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	// 用 readline 替代逐行 Scanner：↑/↓ 历史、行编辑、多行粘贴、特殊字符输入。
	// 关键：readline 的 Stdout 指向 a.Stderr，让提示符与输入回显走 stderr，
	// 正文仍走 stdout，保持「stdout 纯净可管道」约定不变。
	rl, err := readline.NewEx(&readline.Config{
		Prompt:          "> ",
		Stdin:           os.Stdin,
		Stdout:          a.Stderr,
		Stderr:          a.Stderr,
		InterruptPrompt: "^C",
		EOFPrompt:       "",
		HistoryLimit:    1000,
	})
	if err != nil {
		a.errorf("chat: %v", err)
		return &ExitError{Code: exitUsage}
	}
	defer rl.Close()

inputLoop:
	for {
		line, err := rl.Readline()
		if err == readline.ErrInterrupt {
			// 等待输入时按 Ctrl+C：清空当前行、重新提示，不退出。
			continue
		}
		if err == io.EOF {
			// Ctrl+D：正常退出。
			fmt.Fprintln(a.Stdout)
			break
		}
		if err != nil {
			break
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		// 多行聚合：粘贴多行代码时 Readline 每次只返回一行，
		// 若括号未闭合则继续读后续行，拼成一次完整输入。
		var buf strings.Builder
		buf.WriteString(line)
		interrupted := false
		for needsMoreLine(buf.String()) {
			rl.SetPrompt("... ")
			next, rerr := rl.Readline()
			rl.SetPrompt("> ")
			if rerr == readline.ErrInterrupt {
				// 续行中 Ctrl+C：放弃本次输入，回到主提示符。
				interrupted = true
				break
			}
			if rerr != nil {
				// 含 io.EOF：续行中读取出错，视为输入结束，正常退出。
				if rerr == io.EOF {
					fmt.Fprintln(a.Stdout)
				}
				break inputLoop
			}
			buf.WriteString("\n")
			buf.WriteString(strings.TrimSpace(next))
		}
		if interrupted {
			continue
		}
		line = buf.String()

		// 裸 exit/quit 与 /exit /quit 等价，降低退出门槛、更符合直觉。
		if line == "exit" || line == "quit" {
			break
		}
		// 以 / 开头的输入按命令处理，其余视为对话内容。
		if strings.HasPrefix(line, "/") {
			newS, newSess, quit := a.handleChatCommand(app, s, sess, store, line, cfgPath, verbose)
			if newS != nil {
				s = newS
			}
			if newSess != nil {
				sess = newSess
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

		// 每次请求独立 ctx：请求中 Ctrl+C 只取消本次请求，会话保留。
		// 请求前清空可能残留的中断信号，避免污染本次请求。
		select {
		case <-sigCh:
		default:
		}

		reqCtx, cancel := context.WithCancel(context.Background())
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case <-sigCh:
				cancel()
			case <-reqCtx.Done():
			}
		}()

		_, err = app.ChatTurn(reqCtx, s, line)

		// cancel 之前判断请求期间的取消状态，之后 cancel 并回收监听 goroutine。
		interrupted = reqCtx.Err() != nil
		cancel()
		wg.Wait()

		if err != nil {
			if interrupted {
				// 用户中断：取消本次请求，留在会话继续。
				continue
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
	// 退出前打印会话 ID，方便下次用 --session 恢复。
	fmt.Fprintf(a.Stderr, "会话 id: %s（下次可用 --session %s 恢复）\n", sess.ID, sess.ID)
	return nil
}

// needsMoreLine 判断累计输入是否还有未闭合的括号，用于把粘贴的多行代码
// 聚合成一次完整输入。只统计 (){}[] 的配对、忽略引号，避免中文/英文
// 不配对引号（如单个 " 引出代码）误触发续行。
func needsMoreLine(s string) bool {
	var round, curly, square int
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			round++
		case ')':
			round--
		case '{':
			curly++
		case '}':
			curly--
		case '[':
			square++
		case ']':
			square--
		}
	}
	return round > 0 || curly > 0 || square > 0
}

// handleChatCommand 处理 /help /exit /clear /model /session 命令。
// 返回三个值：新的 session（/model 或 /session switch 切换时替换，其余返回原指针）、
// 新的 chatSession（/session new/switch 时替换，其余返回 nil）、是否退出。
func (a *App) handleChatCommand(app *Application, s *session, sess *chatSession, store *sessionStore, line, cfgPath string, verbose bool) (*session, *chatSession, bool) {
	fields := strings.Fields(line)
	switch fields[0] {
	case "/help":
		fmt.Fprint(a.Stdout, chatHelpText)
	case "/exit", "/quit":
		return s, nil, true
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
			return s, nil, false
		}
		// 切换模型：保留可见历史，按新模型重新组装 Provider 与请求。
		newS, err := app.PrepareChat(cfgPath, fields[1], "", verbose)
		if err != nil {
			a.errorf("chat: %v", err)
			return s, nil, false
		}
		newS.request.Messages = s.request.Messages
		sess.Model = newS.resolve.Name
		sess.UpdatedAt = time.Now()
		fmt.Fprintf(a.Stdout, "已切换到模型: %s\n", newS.resolve.Name)
		return newS, nil, false
	case "/session":
		return a.handleSessionCommand(app, s, sess, store, fields, cfgPath, verbose)
	default:
		fmt.Fprintf(a.Stderr, "未知命令: %s（输入 /help 查看可用命令）\n", fields[0])
	}
	return s, nil, false
}

// handleSessionCommand 处理 /session 子命令：list / new / switch / delete。
func (a *App) handleSessionCommand(app *Application, s *session, sess *chatSession, store *sessionStore, fields []string, cfgPath string, verbose bool) (*session, *chatSession, bool) {
	sub := "list"
	if len(fields) > 1 {
		sub = fields[1]
	}
	switch sub {
	case "list", "ls":
		sessions, err := store.list()
		if err != nil {
			a.errorf("chat: %v", err)
			return s, nil, false
		}
		// 当前会话尚未落盘（刚 new 还没产生对话）时，也并入列表，保证 * 能标记到它。
		seen := false
		for _, ss := range sessions {
			if ss.ID == sess.ID {
				seen = true
				break
			}
		}
		if !seen {
			sessions = append(sessions, *sess)
			sort.Slice(sessions, func(i, j int) bool { return sessions[i].UpdatedAt.After(sessions[j].UpdatedAt) })
		}
		if len(sessions) == 0 {
			fmt.Fprintln(a.Stdout, "（暂无历史会话）")
			return s, nil, false
		}
		fmt.Fprintln(a.Stdout, "历史会话（* 为当前）：")
		for _, ss := range sessions {
			marker := "  "
			if ss.ID == sess.ID {
				marker = "* "
			}
			model := ss.Model
			if model == "" {
				model = "-"
			}
			title := sessionTitle(ss.Messages)
			if title == "" {
				title = "（无内容）"
			}
			fmt.Fprintf(a.Stdout, "%s%-20s %s  %-18s %2d 条消息  %s\n",
				marker, ss.ID, ss.UpdatedAt.Format("2006-01-02 15:04:05"), model, len(ss.Messages), title)
		}
		return s, nil, false

	case "new":
		now := time.Now()
		newSess := &chatSession{
			ID:        fmt.Sprintf("%d", now.UnixNano()),
			Model:     sess.Model,
			CreatedAt: now,
			UpdatedAt: now,
		}
		// 新会话从空历史开始，当前模型与 Provider 保持不变。
		s.request.Messages = nil
		fmt.Fprintf(a.Stdout, "已新建会话: %s\n", newSess.ID)
		return s, newSess, false

	case "switch", "use":
		if len(fields) < 3 {
			fmt.Fprintln(a.Stderr, "用法: /session switch <id>")
			return s, nil, false
		}
		id := fields[2]
		loaded, err := store.load(id)
		if err != nil {
			a.errorf("chat: %v", err)
			return s, nil, false
		}
		// 会话记录了当时的模型名；与当前不一致时按会话模型重新组装 Provider。
		if loaded.Model != "" && loaded.Model != s.resolve.Name {
			newS, err := app.PrepareChat(cfgPath, loaded.Model, "", verbose)
			if err != nil {
				a.errorf("chat: %v", err)
				return s, nil, false
			}
			// 深拷贝，避免与 sess 里的 loaded.Messages 共享底层数组被后续 append 污染。
			newS.request.Messages = append([]provider.Message(nil), loaded.Messages...)
			fmt.Fprintf(a.Stdout, "已切换到会话 %s（模型 %s，%d 条消息）\n", loaded.ID, newS.resolve.Name, len(loaded.Messages))
			return newS, loaded, false
		}
		s.request.Messages = append([]provider.Message(nil), loaded.Messages...)
		fmt.Fprintf(a.Stdout, "已切换到会话 %s（%d 条消息）\n", loaded.ID, len(loaded.Messages))
		return s, loaded, false

	case "delete", "rm", "del":
		if len(fields) < 3 {
			fmt.Fprintln(a.Stderr, "用法: /session delete <id>")
			return s, nil, false
		}
		id := fields[2]
		if id == sess.ID {
			fmt.Fprintln(a.Stderr, "不能删除当前会话；请先 /session new 或 /session switch 到其他会话")
			return s, nil, false
		}
		if err := store.delete(id); err != nil {
			a.errorf("chat: %v", err)
			return s, nil, false
		}
		fmt.Fprintf(a.Stdout, "已删除会话: %s\n", id)
		return s, nil, false

	default:
		fmt.Fprintln(a.Stderr, "用法: /session [list|new|switch <id>|delete <id>]")
		return s, nil, false
	}
}

// sessionTitle 提取会话第一条用户消息作为标题预览，折叠空白并截断，避免换行破坏列表排版。
func sessionTitle(msgs []provider.Message) string {
	for _, m := range msgs {
		if m.Role != provider.RoleUser {
			continue
		}
		s := strings.Join(strings.Fields(m.Content), " ")
		const maxRunes = 32
		r := []rune(s)
		if len(r) > maxRunes {
			return string(r[:maxRunes]) + "…"
		}
		return s
	}
	return ""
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
		return st.load(id)
	}

	now := time.Now()
	return &chatSession{
		ID:        fmt.Sprintf("%d", now.UnixNano()),
		Model:     model,
		CreatedAt: now,
		UpdatedAt: now,
	}, nil
}

// load 加载指定 id 的会话，不存在或损坏时返回错误。
func (st *sessionStore) load(id string) (*chatSession, error) {
	if !validSessionID(id) {
		return nil, fmt.Errorf("config: invalid session id %q", id)
	}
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

// list 列出目录下全部会话，按更新时间倒序；目录不存在时视为空。
func (st *sessionStore) list() ([]chatSession, error) {
	entries, err := os.ReadDir(st.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []chatSession
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(st.dir, e.Name()))
		if err != nil {
			continue
		}
		var s chatSession
		if err := json.Unmarshal(b, &s); err != nil {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

// delete 删除指定 id 的会话文件。
func (st *sessionStore) delete(id string) error {
	if !validSessionID(id) {
		return fmt.Errorf("config: invalid session id %q", id)
	}
	return os.Remove(filepath.Join(st.dir, id+".json"))
}

// validSessionID 限制会话 ID 只含字母数字与 - _，防止路径穿越（如 ../../etc）。
func validSessionID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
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

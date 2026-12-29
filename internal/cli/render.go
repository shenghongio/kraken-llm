package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// ANSI 颜色与样式。仅在 stdout 为终端时使用，避免污染管道输出。
const (
	ansiReset = "\x1b[0m"
	ansiCode  = "\x1b[36m" // 青色：代码
	ansiBold  = "\x1b[1m"  // 粗体：强调
)

// markdownRenderer 在流式输出时给 Markdown 做轻量着色：
// 多行代码块（```围栏）与行内代码（`x`）用青色，**粗体**用高亮。
// 非 TTY 时完全透传，保持 stdout 纯净可管道。
type markdownRenderer struct {
	w           io.Writer
	enabled     bool
	inCodeBlock bool
	lineBuf     []byte
}

// newMarkdownRenderer 仅在 w 是终端时启用着色，否则透传。
func newMarkdownRenderer(w io.Writer) *markdownRenderer {
	enabled := false
	if f, ok := w.(*os.File); ok {
		enabled = isTerminal(f)
	}
	return &markdownRenderer{w: w, enabled: enabled}
}

func isTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	st, err := f.Stat()
	if err != nil {
		return false
	}
	return st.Mode()&os.ModeCharDevice != 0
}

// Write 实现 io.Writer：按字节累积，遇到换行输出一行。
// 非 TTY 时直接透传，零开销且不注入任何 ANSI。
func (r *markdownRenderer) Write(p []byte) (int, error) {
	if !r.enabled {
		return r.w.Write(p)
	}
	n := len(p)
	for _, b := range p {
		r.lineBuf = append(r.lineBuf, b)
		if b == '\n' {
			r.flushLine()
		}
	}
	return n, nil
}

// Close 刷新残余的最后一行（可能不带换行）。
func (r *markdownRenderer) Close() error {
	if r.enabled && len(r.lineBuf) > 0 {
		r.flushLine()
	}
	return nil
}

func (r *markdownRenderer) flushLine() {
	line := string(r.lineBuf)
	r.lineBuf = r.lineBuf[:0]
	trimmed := strings.TrimSpace(line)
	// 围栏行：``` 或 ```lang，切换代码块状态。
	if strings.HasPrefix(trimmed, "```") {
		r.inCodeBlock = !r.inCodeBlock
		fmt.Fprint(r.w, ansiCode+line+ansiReset)
		return
	}
	if r.inCodeBlock {
		fmt.Fprint(r.w, ansiCode+line+ansiReset)
		return
	}
	fmt.Fprint(r.w, renderInline(line))
}

// renderInline 对行内 `code` 与 **bold** 做 ANSI 着色。
// 轻量状态机，不处理嵌套与转义；标记未闭合时原样输出剩余部分。
func renderInline(line string) string {
	var out strings.Builder
	i := 0
	for i < len(line) {
		if strings.HasPrefix(line[i:], "**") {
			end := strings.Index(line[i+2:], "**")
			if end < 0 {
				out.WriteString(line[i:])
				break
			}
			end += i + 2
			out.WriteString(ansiBold + line[i+2:end] + ansiReset)
			i = end + 2
			continue
		}
		if line[i] == '`' {
			end := strings.IndexByte(line[i+1:], '`')
			if end < 0 {
				out.WriteString(line[i:])
				break
			}
			end += i + 1
			out.WriteString(ansiCode + line[i+1:end] + ansiReset)
			i = end + 1
			continue
		}
		out.WriteByte(line[i])
		i++
	}
	return out.String()
}

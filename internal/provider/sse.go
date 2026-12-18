package provider

import (
	"bufio"
	"io"
	"strings"
)

// 单行SSE的最大长度，上游可能吧争端长文本塞进一行，默认64kb,缓存会报错，
// 显式放宽到 1MB，避免长回答在中途因扫描器溢出而失败。
// TODO: 后续通过配置文件控制
const maxSSELineSize = 1 << 20

// SSEEvent 是一条解析完成的事件负载
type SSEEvent struct {
	// Data 是 data之后的内容，去掉字段名与一个可选的前导空格，多行 data按规范以 \n 拼接
	Data string
}

// SSEReader 逐条读取SSE事件,只实现本项目需要的子集：注释行，data行，空行分隔
type SSEReader struct {
	scanner *bufio.Scanner
	// done 在到达流末尾后置正，避免重复读取
	done bool
}

// NewSSEReader 构造读取器，底层r 的关闭由调用方负责
func NewSSEReader(r io.Reader) *SSEReader {
	sr := bufio.NewScanner(r)
	sr.Buffer(make([]byte, 0, 64*1024), maxSSELineSize)
	return &SSEReader{scanner: sr}
}

// Next 返回下一条事件
// 返回io.EOF 表示流正常技术，其他错误表示读取失败，调用方应停止读取
// 解析规则：
//   - 以 ":" 开头的行是注释
//   - "data" 之后累积负载，遇到空行时作为一条完整事件返回
//   - event:/id:/retry: 等字段本版本不使用静默跳过
func (s *SSEReader) Next() (*SSEEvent, error) {
	if s.done {
		return nil, io.EOF
	}
	var dataLines []string
	for s.scanner.Scan() {
		line := s.scanner.Text()

		// 空行代表事件边界，若此前没有 data,说明是多余分隔，继续读下一条
		// 否则会把空的事件抛给上层.
		if line == "" {
			if len(dataLines) == 0 {
				continue
			}
			return &SSEEvent{Data: strings.Join(dataLines, "\n")}, nil
		}

		// 注释行不参与负载，常勇于保持长链接活跃
		if strings.HasPrefix(line, ":") {
			continue
		}

		// 只处理 data字段，规范规定字段名后的一个可选空格要去掉
		if rest, ok := strings.CutPrefix(line, "data:"); ok {
			dataLines = append(dataLines, strings.TrimPrefix(rest, " "))
		}
	}
	// Scanner 结束： 先检查读取错误，再交付未能以空行收尾的残留事件.
	// 负责会丢掉上游最后一小段内容
	if err := s.scanner.Err(); err != nil {
		return nil, err
	}
	s.done = true
	if len(dataLines) > 0 {
		return &SSEEvent{Data: strings.Join(dataLines, "\n")}, nil
	}
	return nil, io.EOF
}

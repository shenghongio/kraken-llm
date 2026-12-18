package provider

import (
	"io"
	"strings"
	"testing"
)

// TestSSEReaderBasic 验证标准事件序列：data 行 + 空行分隔。
func TestSSEReaderBasic(t *testing.T) {
	input := "data: {\"a\":1}\n\ndata: {\"b\":2}\n\n"
	r := NewSSEReader(strings.NewReader(input))

	var got []string
	for {
		ev, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		got = append(got, ev.Data)
	}
	want := []string{`{"a":1}`, `{"b":2}`}
	if len(got) != len(want) {
		t.Fatalf("got %d events, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("event %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestSSEReaderIgnoreComments 验证以冒号开头的注释行（心跳）被忽略。
func TestSSEReaderIgnoreComments(t *testing.T) {
	input := ":heartbeat\n\ndata: hello\n\n"
	r := NewSSEReader(strings.NewReader(input))

	ev, err := r.Next()
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if ev.Data != "hello" {
		t.Errorf("Data = %q, want %q", ev.Data, "hello")
	}
}

// TestSSEReaderMultiLineData 验证多行 data 按规范以 \n 拼接为一条事件。
func TestSSEReaderMultiLineData(t *testing.T) {
	input := "data: line1\ndata: line2\n\n"
	r := NewSSEReader(strings.NewReader(input))

	ev, err := r.Next()
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if ev.Data != "line1\nline2" {
		t.Errorf("Data = %q, want %q", ev.Data, "line1\nline2")
	}
}

// TestSSEReaderTrailingWithoutBlank 验证上游未以空行收尾时，尾段仍需交付。
func TestSSEReaderTrailingWithoutBlank(t *testing.T) {
	input := "data: tail"
	r := NewSSEReader(strings.NewReader(input))

	ev, err := r.Next()
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if ev.Data != "tail" {
		t.Errorf("Data = %q, want %q", ev.Data, "tail")
	}
	// 再读一次应得到 io.EOF。
	if _, err := r.Next(); err != io.EOF {
		t.Errorf("second Next err = %v, want io.EOF", err)
	}
}

// TestSSEReaderEmptyEvent 验证多余的连续空行不会产生空事件。
func TestSSEReaderEmptyEvent(t *testing.T) {
	input := "\n\n\ndata: x\n\n\n\n"
	r := NewSSEReader(strings.NewReader(input))

	ev, err := r.Next()
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if ev.Data != "x" {
		t.Errorf("Data = %q, want %q", ev.Data, "x")
	}
}

// TestSSEReaderDonePassThrough 验证 [DONE] 作为普通负载透传，
// 由上层协议自行判断其语义。
func TestSSEReaderDonePassThrough(t *testing.T) {
	input := "data: [DONE]\n\n"
	r := NewSSEReader(strings.NewReader(input))

	ev, err := r.Next()
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if ev.Data != "[DONE]" {
		t.Errorf("Data = %q, want %q", ev.Data, "[DONE]")
	}
}

// TestSSEReaderNoDataField 验证 event/id/retry 等非 data 字段被跳过。
func TestSSEReaderNoDataField(t *testing.T) {
	input := "event: ping\nid: 1\nretry: 100\ndata: payload\n\n"
	r := NewSSEReader(strings.NewReader(input))

	ev, err := r.Next()
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if ev.Data != "payload" {
		t.Errorf("Data = %q, want %q", ev.Data, "payload")
	}
}

// TestSSEReaderEOF 验证空输入直接返回 io.EOF。
func TestSSEReaderEOF(t *testing.T) {
	r := NewSSEReader(strings.NewReader(""))
	if _, err := r.Next(); err != io.EOF {
		t.Errorf("err = %v, want io.EOF", err)
	}
}

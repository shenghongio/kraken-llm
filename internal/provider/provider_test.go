package provider

import (
	"testing"
	"unicode/utf8"
)

// TestTruncate 覆盖错误响应体截断的各类边界。
// 重点回归两类历史缺陷：负数导致切片越界 panic、多字节字符被切断成乱码。
func TestTruncate(t *testing.T) {
	tests := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{name: "短于上限时原样返回", in: "hello", n: 10, want: "hello"},
		{name: "等于上限时原样返回", in: "hello", n: 5, want: "hello"},
		{name: "超出上限时截断并加省略号", in: "hello world", n: 5, want: "hello..."},
		{name: "空内容且上限为 0", in: "", n: 0, want: ""},
		{name: "有内容且上限为 0", in: "hello", n: 0, want: "..."},
		{name: "上限为负数不 panic", in: "hello", n: -1, want: "..."},
		{name: "截断点落在中文中间时回退到字符边界", in: "你好世界", n: 7, want: "你好..."},
		{name: "截断点正好在字符边界", in: "你好世界", n: 6, want: "你好..."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Truncate([]byte(tt.in), tt.n); got != tt.want {
				t.Errorf("Truncate(%q, %d) = %q, want %q", tt.in, tt.n, got, tt.want)
			}
		})
	}
}

// TestTruncateKeepsValidUTF8 保证任意截断长度下结果都是合法 UTF-8，
// 否则错误信息在终端或日志里会显示为乱码。
func TestTruncateKeepsValidUTF8(t *testing.T) {
	in := []byte("上游返回了一段很长的中文错误信息")
	for n := 0; n <= len(in); n++ {
		if got := Truncate(in, n); !utf8.ValidString(got) {
			t.Fatalf("Truncate(in, %d) = %q 不是合法 UTF-8", n, got)
		}
	}
}

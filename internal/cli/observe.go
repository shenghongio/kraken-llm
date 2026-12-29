package cli

import (
	"fmt"
	"io"
	"time"
)

// 请求的三种状态
const (
	statusOK       = "ok"
	statusError    = "error"
	statusCanceled = "canceled"
)

// requestRecord 是一次请求的单轮观测数据，纯数据，不含行为.
// 所有事件字段在CLI 层采集，provider包不参与记时
type requestRecord struct {
	Provider string
	Model    string
	Start    time.Time
	Elapsed  time.Duration
	// TTFT 只在流式且已收到首段非空文本时有意义。
	// HasTTFT 用独立布尔表达 [是否收到过首段] 避免用0值混淆含义
	HasTTFT bool
	TTFT    time.Duration
	Status  string
	// FinishReason 是上游返回的结束原因原文（如 STOP/MAX_TOKENS），
	// 空值表示上游未提供；非空时随观测行输出，便于定位截断来源。
	FinishReason string
	Usage        *UsageView
	// Verbose 决定结束时是否输出统计行，由 CLI 在创建记录时注入一次，
	// 后续（含 V0.5 chat 每轮）不再重复传递。
	Verbose bool
}

// UsageView 是 usage的快照，nil 表示上游未返回用量.
type UsageView struct {
	InputTokens  int
	OutputTokens int
	TotalTokens  int
}

// markFirstText  在收到首段非空文本时记录，TTFT,之后重复调用
func (r *requestRecord) markFirstText(now time.Time) {
	if r.HasTTFT {
		return
	}
	r.HasTTFT = true
	r.TTFT = now.Sub(r.Start)
}

// finish 在请求结束时收敛耗时与状态，返回同一记录便于链式调用.
func (r *requestRecord) finish(status string, now time.Time) *requestRecord {
	r.Status = status
	r.Elapsed = now.Sub(r.Start)
	return r
}

// printIfVerbose 在 Verbose为真时把统计写入到w,否则什么都不做
func (r *requestRecord) printIfVerbose(w io.Writer) {
	if r.Verbose {
		writeRecord(w, r)
	}
}

//	writeRecord 把统计行写入到 w
//
// 约定： 只写stderr,整行一条，字段顺序固定，便于后续复用
// 非流式不输出 ttft字段，而不是输出ttft=0
func writeRecord(w io.Writer, r *requestRecord) {
	// [obs] 前缀把观测行与正文/提示符明显区分，缓解 stdout/stderr 异步合并时的视觉混乱。
	fmt.Fprint(w, "[obs] ")
	fmt.Fprintf(w, "provider=%s model=%s ts=%s", r.Provider, r.Model, r.Start.Format(time.RFC3339))
	if r.HasTTFT {
		fmt.Fprintf(w, " ttft=%s", r.TTFT)
	}
	fmt.Fprintf(w, " elapsed=%s status=%s", r.Elapsed, r.Status)
	if r.FinishReason != "" {
		fmt.Fprintf(w, " finish=%s", r.FinishReason)
	}
	if r.Usage != nil {
		fmt.Fprintf(w, " input=%d output=%d total=%d", r.Usage.InputTokens, r.Usage.OutputTokens, r.Usage.TotalTokens)
	}
	fmt.Fprintln(w)
}

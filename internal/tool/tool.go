package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/shenghongio/kraken-llm/internal/provider"
)

// ErrNotFound 表示指定的工具未注册
var ErrNotFound = errors.New("tool: not found")

// Result 是工具执行结果。IsError 为 true 时 Output 是错误描述，
// 仍应作为 tool 消息回传给模型，让模型据此纠正（而非中断 Agent Loop）。

type Result struct {
	Output  string
	IsError bool
}

// Executor 执行一次工具调用。args 是模型给出的参数 JSON（可能为空）。
// 返回 error 表示工具内部致命错误，会被 Registry 统一转成 IsError 结果回传。
type Executor func(ctx context.Context, args json.RawMessage) (Result, error)

type entry struct {
	fn       provider.ToolFunction
	executor Executor
	schema   *jsonschema.Schema // 预编译参数 schema，nil 表示无参数
}

// Registry 持有已注册工具，负责发现、参数校验与执行。
// 它与 Provider 层解耦：Provider 只拿到工具声明（[]provider.Tool），
// 不感知这里如何执行；这里也不感知任何具体模型协议
type Registry struct {
	mu    sync.RWMutex
	tools map[string]entry
	order []string // 注册顺序，保证list输出稳定
}

// NewRegistry 构造一个空的工具注册表
func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]entry)}
}

// Register 注册工具，fn.Parameters 为空表示改工具无参数
// 参数 schema 在注册时预编译,重复注册同名工具会报错
func (r *Registry) Register(fn provider.ToolFunction, executor Executor) error {
	if fn.Name == "" {
		return errors.New("tool: register empty name")
	}
	if executor == nil {
		return fmt.Errorf("tool: register %s: nill executor", fn.Name)
	}
	var sch *jsonschema.Schema
	if len(fn.Parameters) > 0 {
		var err error
		sch, err = compileSchema(fn.Name, fn.Parameters)
		if err != nil {
			return fmt.Errorf("tool: register %s: %w", fn.Name, err)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.tools[fn.Name]; exists {
		return fmt.Errorf("tool: register %s: already registered", fn.Name)
	}
	r.tools[fn.Name] = entry{fn: fn, executor: executor, schema: sch}
	r.order = append(r.order, fn.Name)
	return nil
}

// List返回所有工具声明，给Provider 层提供翻译的协议tools数组
// 按照注册顺序输出，保证每次结果稳定

func (r *Registry) List() []provider.Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]provider.Tool, 0, len(r.order))
	for _, name := range r.order {
		out = append(out, provider.Tool{Type: "function", Function: r.tools[name].fn})
	}
	return out
}

// Get返回工具描述，未注册时第二个返回值为false

func (r *Registry) Get(name string) (provider.ToolFunction, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.tools[name]
	if !ok {
		return provider.ToolFunction{}, false
	}
	return e.fn, true
}

// Validate 校验参数是否符合工具声明的 JSON Schema。
// args 为空或 null 视为空对象（模型未传参数）。
func (r *Registry) Validate(name string, args json.RawMessage) error {
	r.mu.RLock()
	e, ok := r.tools[name]
	r.mu.RUnlock()
	if !ok {
		return fmt.Errorf("tool: validate %s: %w", name, ErrNotFound)
	}
	if e.schema == nil {
		return nil
	}
	v, err := normalizeArgs(args)
	if err != nil {
		return fmt.Errorf("tool: %s: 参数不是合法 JSON: %w", name, err)
	}
	if err := e.schema.Validate(v); err != nil {
		return fmt.Errorf("tool: %s: 参数校验失败: %w", name, err)
	}
	return nil
}

// Execute 先校验参数再执行工具。返回的 Result 总是可回传的：
// 参数错误 / 执行错误都会以 IsError=true 的形式返回（回传给模型纠正），
// 只有工具未注册才返回 error（编程错误，应中断）。
func (r *Registry) Execute(ctx context.Context, name string, args json.RawMessage) (Result, error) {
	r.mu.RLock()
	e, ok := r.tools[name]
	r.mu.RUnlock()
	if !ok {
		return Result{}, fmt.Errorf("tool: execute %s: %w", name, ErrNotFound)
	}
	if err := r.Validate(name, args); err != nil {
		return Result{Output: err.Error(), IsError: true}, nil
	}
	res, err := e.executor(ctx, args)
	if err != nil {
		return Result{Output: err.Error(), IsError: true}, nil
	}
	return res, nil
}

// compileSchema 预编译参数的JSON Schema
func compileSchema(name string, schemaJSON json.RawMessage) (*jsonschema.Schema, error) {
	compiler := jsonschema.NewCompiler()
	url := "schema:" + name
	if err := compiler.AddResource(url, bytes.NewReader(schemaJSON)); err != nil {
		return nil, fmt.Errorf("parse paramenters schema: %w", err)
	}
	return compiler.Compile(url)
}

// normalizeArgs 把原始参数 JSON 归一化成 any 供 schema.Validate 使用。
// 空参数视为空对象。
func normalizeArgs(args json.RawMessage) (any, error) {
	if len(args) == 0 || string(args) == "null" {
		return map[string]any{}, nil
	}
	var v any
	if err := json.Unmarshal(args, &v); err != nil {
		return nil, err
	}
	return v, nil
}

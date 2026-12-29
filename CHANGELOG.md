# Changelog

本文件记录项目的所有重要变更。

格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

## [Unreleased]

### 新增

- Skill 管理与审计：`internal/skill` 提供本地/Git 安装、inspect、lint 与
  load 安全读取（不跟随符号链接、不执行脚本、路径限制在 skill 目录内）；
  `internal/audit` 提供需求审计，复用 `provider.Provider` 抽象、不绑定具体厂商，
  模型产出经 Go 侧结构与语义校验（summary 计数重算、证据文件必须真实存在、
  status/gap_type 限制在合法枚举内）
- `krai sk` 命令组：`sk ls` / `sk show` / `sk add` / `sk lint` / `sk audit`
  （`skill`、`list`、`inspect`、`install` 为兼容别名）
- 模型级数值采样参数 `top_p` / `top_k`：与 `temperature` 同层处理，
  走独立结构体字段（config → model → provider → cli → 各 Provider 透传）。
  `top_p` 跨厂商通用；`top_k` 仅 Gemini 生效（OpenAI 协议无此字段，忽略）
- Provider 级参数路由：枚举参数继续走 `params` 透传，OpenAI 侧由
  `MarshalJSON` 平铺到请求体顶层；Gemini 侧新增 `applyParams` 集中路由，
  把 `service_tier` 映射到顶层字段（Gemini 参数分层：采样参数在
  `generationConfig`，服务档位在顶层），后期新增枚举参数只需加一条 case
- 能力注册表新增参数常量 `top_p` / `top_k` / `service_tier`，
  请求发送前对 `top_p` / `top_k` 做三态拦截，`service_tier` 走取值校验

### 变更

- CLI 从手写参数解析迁移到 `spf13/cobra`，短命令作为主要入口：
  `ls`（models）、`ver`（version）、`sk`（skill），原命令名保留为兼容别名
- 二进制产物名由 `kraken` 改为 `krai`（Makefile、根命令 Use、错误输出前缀、
  版本输出同步更新）
- 退出码统一为四类：0 无阻塞问题 / 1 审计阻塞发现（missing、conflict）/
  2 用法与配置错误 / 3 模型调用与执行失败；统一由 main.go 处理，
  业务命令不再直接调用 os.Exit

### 修复

- `ParamSpecConfig` 的 YAML tag 由 `value` 修正为 `values`，
  修复映射写法（`{values: [...], default: ...}`）解析时取值丢失的问题
- `ParamSpecConfig.UnmarshalYAML` 标量判断由 `!=` 修正为 `==`，
  修复标量简写（`temperature: unsupported`）无法解析的问题
- OpenAI `MarshalJSON` 平铺条件由 `!exists` 修正为 `exists`，
  修复 Params 无法平铺、反而覆盖固定字段的问题
- 审计默认输出上限由 8192 提升至 16384：深度思考模型（如 kimi-k3 系列）
  的 reasoning 与正文共享 token 预算，原上限被思考过程耗尽后报告被截断，
  导致 `parse report: unexpected end of JSON input`
- 审计新增截断结束原因检测：`finish_reason` 为 length/max_tokens 时
  直接返回明确的 `model output truncated` 错误，而非含糊的 JSON 解析失败

## [0.4.0]

Model Registry：V0.4 主题是把「模型别名 / API Model ID / 精确版本能力」三者分离，
并在请求发送前做本地能力校验。

### 新增

- 配置模型新增 `model`（API Model ID）与 `capabilities`（能力引用）字段，
  与 `name`（别名）三者分离；旧配置（只写 name + provider）行为不变
- `internal/model` 能力注册表：三态 `supported` / `unsupported` / `unknown`，
  未登记的模型与参数一律按 unknown 处理，绝不静默当作支持
- 请求发送前本地能力校验：`-s` 系统指令与 `--stream` 流式若被明确标记为
  unsupported，则本地拦截并给出清晰错误，不再发出必然失败的请求

### 变更

- CLI 构造 provider 时改传 `ModelID`（API Model ID）而非 `Name`（别名），
  回退逻辑收敛在 `model.FromConfig`，provider 层零改动

### 工程

- 新增 8 个测试：model 5、config 1、cli 2

## [0.3.0]

可观测性：V0.3 主题是把「单次请求发生了什么」变成一行可读的观测记录。

### 新增

- `krai version` 子命令，输出构建版本号（默认 `dev`，可 `-ldflags` 覆盖）
- `-v` 从「只显示 token 用量」扩展为完整观测行，写入 stderr：
  `provider` / `model` / `ts` / `ttft` / `elapsed` / `status` /
  `input` / `output` / `total`
- TTFT（首段非空文本到达耗时），仅流式输出，
  用独立布尔标记首段，避免 0 值歧义
- 非流式路径的结束原因截断提示，与流式一致（`isTruncated` 统一判断）

### 变更

- 构建产物统一输出到 `bin/`，构建前自动清理同名旧产物；`bin/` 已排除出 git
- Makefile `fmt` 与 `fmt-check` 统一使用 gofmt，
  消除「检查报错但格式化修不掉」的不一致

### 工程

- 观测逻辑抽成 `requestRecord` 结构，`Verbose` 在创建记录时注入一次，
  后续不再重复传参
- CLI 新增 4 个测试：`version`、非流式 `-v` 观测行、流式 `ttft`、
  非流式截断提示

## [0.2.0]

流式输出：V0.2 主题是把「等完整回复」改为「边收边打」。

### 新增

- Provider 层流式契约：`StreamEvent`、`Stream`（`Recv`/`Close`）、
  `StreamingProvider` 三个类型，与 `Provider` 解耦，
  因此不强制所有 provider 实现流式
- 通用 SSE 解析器 `SSEReader`，Gemini 与 OpenAI 兼容端点共用一份实现：
  支持注释行、多行 `data`、空事件、文件末尾残留段与 `[DONE]` 透传
- Gemini provider：非流式 `generateContent` 与
  流式 `streamGenerateContent?alt=sse`
- OpenAI 兼容端点流式：请求带 `stream: true`，
  并通过 `stream_options.include_usage` 取回 token 用量；
  同时覆盖 OpenAI 官方与火山方舟（Ark）
- `krai ask --stream`：边收边打印，流结束后补换行，
  用量与诊断信息仍写入 stderr
- `Response` 新增 `FinishReason`：非 `stop`/`STOP` 时在 stderr 提示可能被截断

### 修复

- Gemini 端点路径缺少斜杠导致 404
- Gemini 返回大写 `STOP`、OpenAI 兼容端点返回小写 `stop`，
  统一转大写比较，避免大小写差异误报「回复被截断」
- 流式输出误用 `Fprintln` 导致每个增量片段独占一行，
  文字被拆成多行；改为 `Fprint` 后恢复自然的打字机效果

### 工程

- 流式测试全部基于 `httptest`，覆盖正常流、`[DONE]` 转 `io.EOF`、
  非 2xx、非法 JSON、空段跳过、`Close` 幂等、缺配置校验
- CLI 流式测试分开捕获 stdout 与 stderr，
  用于固化「正文进 stdout、诊断进 stderr」的分流约定

### 已知限制

- 仅使用响应的第一个 choice
- 无会话持久化与上下文文件管理
- 中断流式请求时，已打印的部分内容不回滚

## [0.1.0]

初始版本：可用的最小闭环。

### 新增

- Provider 抽象接口，区分共享请求/响应结构与 provider 私有结构
- OpenAI provider，同时兼容 OpenAI 官方与火山方舟（Ark）的
  OpenAI 兼容端点
- `krai ask`：一次性问答，支持指定模型与系统提示词
- `krai ls`：列出配置中的模型并标记默认模型
- `--verbose` 输出 token 用量到 stderr
- 配置文件加载与启动期校验：默认模型存在性、模型名唯一性、
  provider 引用有效性
- 密钥管理：环境变量优先，配置文件兜底
- 请求超时与最大输出 token 的默认值兜底

### 工程

- 格式、静态检查、测试三合一的 `make check` 提交前基线
- 全部测试基于 `httptest` 本地 mock，不依赖真实凭据
- 退出码区分运行失败（1）与用法错误（2）

### 已知限制

- 仅支持非流式请求
- 仅实现 OpenAI 兼容协议；Gemini、Anthropic 尚未实现
- 未处理 `finish_reason`（如长度截断、内容过滤）
- 仅使用响应的第一个 choice
- 无会话持久化与上下文文件管理
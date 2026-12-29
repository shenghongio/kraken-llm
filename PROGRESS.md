# Kraken LLM 开发进度与决策记录

> 更新于 2026-12-29，分支 `dev/v0.5`。CLI 已迁移至 cobra（短命令 `ls` / `ver` / `sk`），二进制产物名改为 `krai`；Skill 管理（install / show / lint / audit）与 V0.5 交互式对话已落地。
> 本文档记录各阶段已完成内容、过程中遗漏或踩到的问题、以及待决策事项。

---

## 一、当前状态总览

| 项 | 状态 |
|---|---|
| 分支 | `dev/v0.5` |
| 工作区 | 含未提交改动（audit 包、skill 包、CLI cobra 改造、二进制改名 krai） |
| 格式 / 静态检查 | `make check`（fmt-check → vet → test）全绿 |
| 测试 | 8 个包全部通过，共 186 个测试函数 |
| 依赖 | `cobra`、`readline`、`jsonschema/v6`、`yaml.v3`（+ 传递依赖） |
| 工具链 | mise 固定 Go 1.27.1（`mise.toml`） |
| 生产代码规模 | 约 4632 行（不含测试） |

### 提交历史

| 提交 | 说明 |
|---|---|
| `c01fef0` | feat: V0.5 前置地基（Role 扩展 + Response.ToolCalls + Application 层） |
| `78022ea` | docs: 同步 PROGRESS 提交历史与 V0.4 收尾状态 |
| `5d86390` | feat: V0.4 收尾（thinking 落地 + 参数常量补齐 + kimi 深度思考兼容） |
| `3fb0ac0` | feat: V0.4 常用参数扩展（top_p / top_k / service_tier） |
| `c111405` | feat: V0.4 Model Registry 基础（别名/API Model ID/能力三态分离） |
| `fab39fa` | docs: 新增项目总体设计文档 |
| `971a65a` | feat: V0.3 可观测性与 version 子命令 |
| `8cac1e0` | docs: 统一文档与代码基线的若干不一致 |
| `6a4377a` | fix: 修正错误输出前缀粘连与取消提示 |
| `08f79c1` | feat: V0.2 流式输出与 Gemini provider |
| `1dba111` | feat: Kraken LLM V0.1 最小可用闭环 |
| `9980854` | project initial commit |

### 测试分布

| 包 | 测试数 | 说明 |
|---|---|---|
| `internal/cli` | 42 | 子命令、退出码、stdout/stderr 分流、流式输出、观测行、截断提示、version、能力校验、skill audit CLI |
| `internal/audit` | 28 | Mock LLM、JSON 结构校验、审计结果校验、截断检测 |
| `internal/skill` | 41 | 安装、inspect、路径安全、Git 来源、load 安全读取 |
| `internal/config` | 19 | 加载、校验、密钥解析、敏感字段、Model Registry 字段 |
| `internal/model` | 9 | 模型解析、别名/API Model ID 分离、能力三态、参数取值校验 |
| `internal/provider` | 2 | 共享工具（截断） |
| `internal/provider`（SSE） | 8 | SSE 解析边界 |
| `internal/provider/gemini` | 20 | 非流式 + 流式 |
| `internal/provider/openai` | 17 | 非流式 + 流式（含 ark） |

---

## 二、阶段完成记录

### 阶段 0：项目设计与规范

- 落定 `AGENTS.md` 设计准则，作为全程开发依据。
- `go.mod` 初始化，依赖最小化。

### 阶段 1：V0.1 最小可用闭环（提交 `1dba111`）

**已完成**

| 能力 | 实现 |
|---|---|
| 配置加载 | `internal/config`：YAML 解析、`default_model`、provider 块、模型列表 |
| 密钥解析 | 环境变量优先，配置内 `api_key` 兜底；启动期强制校验 |
| 模型解析 | `internal/model`：按名查表，未命中直接报错，不回退默认 |
| Provider 抽象 | `internal/provider`：最小 `Generate` 接口，不做强制统一层 |
| OpenAI 兼容 | `internal/provider/openai`：OpenAI 官方与火山方舟共用一份实现 |
| CLI | 子命令 `ask` / `models` / `help`，退出码 `0/1/2` 语义化 |
| 输出分流 | 正文走 stdout，诊断走 stderr，可管道 |
| 工程化 | Makefile：`fmt`/`check`/`build`/`armlinux`/`armlinux32`，`CLEAR=1` 显式清缓存，交叉编译 |
| 文档 | README、CHANGELOG、`configs/config.example.yaml` |

**阶段内修复的问题**

1. **`make build` 未走 Makefile 目标** —— 改为 Makefile 驱动，补详细编译日志。
2. **交叉编译缺少平台参数** —— 增加 `armlinux` / `armlinux32` 目标覆盖 linux/arm64 与 ARMv7。
3. **缓存清理语义不清** —— 未做「每次 build 都清缓存」，改为 `CLEAR=1` 显式开关。
4. **配置文件读取路径不透明** —— 明确 `-c` 参数与默认路径，文档补 Gemini 配置示例。
5. **豆包 REST API 有三套端点**（`responses` / `chat` / `messages`）—— 明确只采用 OpenAI 兼容的 `/chat/completions`。
6. **`default_model` 不存在时行为** —— 顶层 `default_model` 为必填项，缺失即启动报错；指定但不存在同样报错（与 `config.Validate` 实现一致）。

**阶段内遗漏**

| 遗漏 | 影响 | 后续处理 |
|---|---|---|
| 非流式响应未记录耗时 | 无法判断慢在哪 | 见 §三 D1 |
| `Response` 无 provider 字段回传 | `-v` 看不到是哪个 provider | V0.3 追踪补齐 |
| 无缓存机制 | 重复请求全量计费 | 设计上刻意不做 |

### 阶段 2：V0.2 流式输出与 Gemini（提交 `08f79c1`）

**已完成**

| 能力 | 实现 |
|---|---|
| 流式契约 | `StreamEvent` / `Stream`（`Recv`/`Close`）/ `StreamingProvider`，与 `Provider` 解耦 |
| SSE 解析器 | `internal/provider/sse.go`：注释行、多行 data、空事件、残留尾段、`[DONE]` 透传 |
| Gemini 接入 | 非流式 `:generateContent` + 流式 `:streamGenerateContent?alt=sse` |
| Gemini 密钥 | 走 `x-goog-api-key` 请求头，不进 URL |
| OpenAI 兼容流式 | `stream: true` + `stream_options.include_usage`，覆盖 OpenAI 官方与 ark |
| `[DONE]` 处理 | 转换为 `io.EOF`，不当作解析错误 |
| 用量采集 | 流式末段 `usage` 回填，`-v` 打印到 stderr |
| CLI `--stream` | 类型断言探测 `StreamingProvider`，逐段 `Fprint` 输出 |
| 中断处理 | context 取消、Ctrl+C 可中断，`defer` 保证 `Close` |
| 截断提示 | `finishReason` 非 `STOP`（大小写不敏感）时告警 |
| 文档 | CHANGELOG 增 `[0.2.0]`，README 增流式章节 |

**阶段内修复的问题**

1. **接口签名写错** —— `OpenStream` 参数误写 `token string`，修正为 `req *Request`。
2. **字段名拼写错误** —— `StreamEvent.Test` → `Text`。
3. **语法笔误** —— `[]bytes(...)` → `[]byte(...)`。
4. **常量名拼写** —— `maxSSELinsSize` → `maxSSELineSize`。
5. **URL 缺斜杠** —— `/modelsgemini-...` → `/models/gemini-...`，否则 404。
6. **`finishReason` 大小写不一致** —— Gemini 返回 `STOP`，OpenAI 返回 `stop`，统一转大写比较，避免误报截断。
7. **流式实现代码漏写** —— 类型断言失败报 `provider ark does not support streaming`，补全 `openai.go` 流式代码后解决。
8. **流式输出每段独占一行** —— `Fprintln` 误用（注释写「不加换行」但代码加），改为 `Fprint`。此前被误判为「模型输出格式」。
9. **过期注释** —— `openai.go` 写着「流式能力属 V0.2，本版刻意不实现」，而流式正在同文件实现。
10. **注释字段名笔误** —— `choices[0].data.content` → `delta.content`。
11. **文件末尾缺换行** —— `gofmt -l` 报错，`gofmt -w` 补上。

**阶段内遗漏**

| 遗漏 | 影响 | 后续处理 |
|---|---|---|
| 流式无 TTFT（首字节延迟）统计 | 无法区分「建连慢」与「生成慢」 | 见 §三 D1 |
| 无 provider 名称回显 | `-v` 只显示 model | 见 §三 D1 |
| 无 `status` 字段 | 无法统计成功率 | 见 §三 D1 |
| 无请求时间戳 | 无法做「按日用量」统计 | 见 §三 D1 |
| 不支持流式的分支不可达 | 已删除 `TestAskStreamUnsupportedProvider` | 记录在案，无需处理 |

### 阶段 3：错误输出体系修正（提交 `6a4377a`）

**已完成**

| 修复 | 说明 |
|---|---|
| `krai llmask` | 前缀 `"krai llm"` 与 `"ask: ..."` 拼接丢空格，改为 `"krai: "` |
| `canceled context canceled` | 取消提示只写一次原因 |
| Ctrl+C 提示粘连正文 | 中断分支补 `Fprintln(Stdout)` |
| 流式 `-v` 打出字面量 `\n` | `"\\n"` → `"\n"` |
| 截断提示冗余模型名 | 去掉，类别改 `ask: warn:` |
| close 失败降级为警告 | `ask: warn: failed to close stream` |
| 错误类别前缀 | provider 类由 CLI 加；config 类由底层包自带，**只在一处产生** |

**阶段内踩到的坑**

1. **双前缀 `ask: config: config:`** —— 第一版在 CLI 手工加 `config:`，但 `config` 与 `model` 包的错误文本已自带该前缀。**单元测试未发现**（只断言退出码），靠真实冒烟才暴露。已补断言固化。

### 阶段 4：V0.3 可观测性（提交 `971a65a`）

**已完成**

| 能力 | 实现 |
|---|---|
| 观测记录 | `requestRecord` 单轮观测数据 + `finish`/`markFirstText` 链式，计时全在 CLI 层，provider 包未动 |
| 观测行输出 | `-v` 写 stderr：`provider` / `model` / `ts` / `ttft` / `elapsed` / `status` / `input` / `output` / `total` |
| TTFT | 仅流式输出，独立布尔 `HasTTFT` 标记首段非空文本，非流式不输出该字段 |
| 三态状态 | `ok` / `error` / `cancelled` 字符串，不引入枚举（D2 保持开放） |
| `version` 子命令 | 输出 `krai: <version>`，默认 `dev`，可 `-ldflags` 覆盖 |
| 非流式截断提示 | `isTruncated` 统一判断流式与非流式结束原因 |
| 构建产物管理 | 统一输出到 `bin/`，构建前自动清理同名旧产物，`bin/` 已排除出 git |
| 工具链一致 | Makefile `fmt` / `fmt-check` 统一 gofmt，修复「检查与格式化范围不一致」 |

**阶段内修复的问题**

1. **字段名拼写** —— `TotalTolens` → `TotalTokens`、`outbut` → `output`。
2. **观测字段命名不一致** —— `start` 与 D1 的 `ts` 不统一，统一为 `ts`。
3. **`-v` 描述过时** —— usage 仍写「print token usage」，改为「print request observability」。
4. **`--stream (Gemini only)` 过时** —— V0.2 已支持 OpenAI/ark 流式，去掉限定。
5. **截断提示文案不一致** —— 流式与非流式统一为全角逗号。
6. **分支与文档不同步** —— 切 `dev/v0.3` 后更新分支记录与路线图状态。

**阶段内新增测试**

- `TestVersionCommand`、`TestAskVerboseRecord`、`TestAskStreamVerboseHasTTFT`、`TestAskNonStreamTruncationNotice`。

### 阶段 5：V0.4 Model Registry 基础（提交 `c111405`）

**已完成**

| 能力 | 实现 |
|---|---|
| 三字段分离 | `ModelConfig` 新增 `model`（API Model ID）与 `capabilities`（能力引用），与 `name`（别名）分离 |
| 运行期回退 | `model.FromConfig`：`model` 空回退到 `name`，`capabilities` 空回退到 `model`，旧配置零改动 |
| 能力注册表 | `internal/model/capabilities.go` 内置 `map[string]*Capabilities`，三态 `supported`/`unsupported`/`unknown`，初始为空 |
| 三态语义 | 未登记一律 `unknown`；`unknown` 放行、`unsupported` 拦截，绝不静默当作支持 |
| 请求参数校验 | CLI 在 Resolve 后、Provider 初始化前校验 `-s`（system_instruction）与 `--stream`（stream） |
| Provider 零改动 | `newProvider` 改传 `ModelID` 而非别名，openai/gemini 实现逻辑不变 |

**设计约束**

1. **未知能力不得静默当作支持**：注册表初始为空，任何未登记模型/参数均返回 `unknown`，不做正向假设。
2. **仅拦截明确 unsupported**：只校验用户显式使用的参数（`-s`、`--stream`），不校验默认的 `MaxTokens`/`Temperature`，避免注册表为空时误伤全部请求。
3. **回退逻辑收敛在 `FromConfig`**：上层（CLI/Provider/配置校验）无感知，向后兼容。

**阶段内新增测试**

- model：`TestFromConfigModelID`、`TestFromConfigCapabilitiesFallback`、`TestCapabilitiesSupported`、`TestCapabilitiesNil`、`TestLookup`
- config：`TestLoadConfigModelRegistry`
- cli：`TestValidateCapabilities`、`TestValidateCapabilitiesNil`

**待办（后续增量）**

- 向注册表填充真实模型能力条目（阶段 6 已完成：config 已登记 8 个模型能力条目）。
- `MaxTokens`/`Temperature` 参数校验（需先明确默认值语义，见 §三 D6）。

---

### 阶段 6：V0.4 常用参数扩展（提交 `3fb0ac0`）

**已完成**

| 能力 | 实现 |
|---|---|
| 数值采样参数 | `top_p` / `top_k` 与 `temperature` 同层处理，走独立结构体字段（config → model → provider → cli → Provider 透传）；`top_p` 跨厂商，`top_k` 仅 Gemini |
| 枚举参数路由 | `service_tier` 等枚举参数走 `params` 透传：OpenAI 侧 `MarshalJSON` 平铺到顶层，Gemini 侧新增 `applyParams` 集中路由到 `serviceTier` 顶层字段 |
| 能力校验 | 新增 `top_p` / `top_k` / `service_tier` 参数常量，请求发送前对 `top_p` / `top_k` 做三态拦截，枚举参数走 `Capabilities.Validate` 取值校验 |
| thinking 深度思考 | 补 `reasoning_effort` / `thinking` 常量；请求侧 ark 的 thinking 是对象 `{"type":"enabled"}` 而非字符串，`MarshalJSON` 做字符串→对象转换；响应侧 kimi 深度思考返回 content 数组，`contentText` 兼容提取 text、忽略 thought（展示放 V0.5）。另：`kimi-k3-1-pro-261024` 始终思考、不使用 thinking 参数，已登记 unsupported |

**参数分层约定**

- 数值采样参数（`temperature` / `top_p` / `top_k` / `max_tokens`）是有界通用集合，走独立字段保类型安全（`params` 是 `map[string]string`，数值入参在 OpenAI 平铺时会发成字符串导致 400）。
- 枚举参数（`reasoning_effort` / `thinking` / `service_tier`）因厂商而异、可能无限增长，走 `params` 透传，换模型只改 config.yaml 与能力表，不改 Go 代码。
- Gemini 参数分层（`generationConfig` 嵌套 + 顶层字段）在包内消化，`applyParams` 是唯一路由点，后期新增枚举参数只加一条 case。

**阶段内修复的问题**

1. **`ParamSpecConfig` YAML tag 单复数不匹配** —— `value` 改为 `values`，映射写法（`{values: [...]}`）的取值此前被静默丢弃。
2. **`ParamSpecConfig.UnmarshalYAML` 判断反了** —— `!=` 改为 `==`，标量简写（`temperature: unsupported`）此前走错分支。
3. **OpenAI `MarshalJSON` 平铺条件反了** —— `!exists` 改为 `exists`，Params 此前不仅不平铺，反而覆盖固定字段。

**阶段内新增测试**

- model：`TestCapabilitiesValidate`（参数取值校验：allowed 枚举、unsupported 拦截、unknown 放行）

**待办（后续增量）**

- GLM 等其他模型 thinking 格式接入（迭代优化）。
- thought 思考内容展示（V0.5）。
- function call 工具调用（V0.5 独立版本）。

---

### 阶段 7：V0.5 前置地基（提交 `c01fef0`）

V0.5 主线（Chat + function call + `-f` 文件上下文）开工前的地基改造，纯类型扩展与职责抽离，不改变现有 `ask` 命令行为。

**已完成**

| 能力 | 实现 |
|---|---|
| Role 扩展 | `RoleSystem` / `RoleTool` 常量补齐，为 function call 第二轮 tool 角色回填做准备（顶层 `Request.SystemInstruction` 保持不变，两者并存） |
| 工具调用结构 | `FunctionCall`（name + arguments）/ `ToolCall`（id + type + function）共享结构，JSON 字段名与 OpenAI 兼容协议天然同构 |
| Response 扩展 | `Response.ToolCalls` 字段，Provider 负责把自家协议 tool_calls 统一映射到共享结构 |
| OpenAI tool_calls 透传 | `chatResponse` 解析 `tool_calls`，`Generate` 直接透传到 `Response.ToolCalls`（协议同构，无需转换） |
| Application 层抽离 | 新增 `internal/cli/application.go`：`Prepare`（配置/模型/Provider/请求组装）与 `Run`（执行/流式/观测收敛）分离，`verbose` 门控日志走 stderr；CLI 层 `runAsk` 瘦身为 flag 解析 + 信号处理 |
| Gemini 侧 | 本版不动：Gemini 工具调用为 `functionCall`（非 `tool_calls`），协议不同，V0.5 主线再接 |

**设计约束**

1. **前置地基零行为变更**：只加类型与抽层，不接入工具循环，`ask` 命令行为与既有测试完全不变。
2. **Gemini 协议差异后置**：`functionCall` 映射留到 V0.5 主线，避免在无消费方的地基阶段引入半成品。

---

### 阶段 8：V0.5 Chat 多轮会话

V0.5 主线 Step 2：交互式多轮对话落地。会话用 JSON 文件持久化到 `~/.kraken/sessions/`（不引入 SQLite）；`ask` 单轮与 `chat` 多轮共用 Application 层 `Prepare`/`Run`，不复制执行逻辑。

**已完成**

| 能力 | 实现 |
|---|---|
| chat 子命令 | `krai chat [flags]`，REPL 循环逐轮调用 `ChatTurn` |
| 会话持久化 | `chatSession` JSON 快照存 `~/.kraken/sessions/<id>.json`，`--session <id>` 恢复 |
| 交互命令 | `/help` `/exit` `/quit` `/clear` `/model [alias]` |
| /model 列表 | 无参数时列出全部可用模型并标记当前项，切换时无需翻配置里的 name |
| 历史回填与回滚 | `ChatTurn` 成功追加 user/assistant 配对；失败回滚本轮 user，保证历史始终配对 |
| 截断续写提示 | chat 截断提示引导「输入『继续』续写」，区别于 ask 的「可能被截断」 |
| 流式超时修复 | `http.Client.Timeout`（总超时）拆为 `Transport.ResponseHeaderTimeout`（兜底响应头挂起）+ 非流式 `Generate` 内 `context.WithTimeout`（保留总超时），流式正文不限时、交给 Ctrl+C |

**设计约束**

1. **渐进式演进**：不破坏 `ask` 现有行为；chat 复用 `prepareSession`/`streamRecv`。
2. **会话只存可见文本历史**：不存 Provider 私有结构（隐藏推理块），保证切换模型后仍能重建上下文。
3. **stdout 纯净**：正文与命令结果走 stdout，诊断与观测走 stderr；提示符 `> ` 归 stderr（UI 装饰）。

**待办（后续增量）**

- **readline 历史 / 行编辑**：当前用 `bufio.Scanner` 无 ↑/↓ 历史与行编辑；计划引入 chzyer/readline，历史持久化 `~/.kraken/history`，并重排 Ctrl+C 语义（读行时清空行、请求中才取消）。
- function call 工具循环（Step 3）。
- thought 思考内容展示（V0.5）。
- `-f` 文件上下文（已移出本计划，后续单独设计）。
- `chat_test.go` 单元测试（ChatTurn 追加/回滚、handleChatCommand、sessionStore 往返）。

---

## 三、待决策事项

### D1. 追踪与用量统计的实现范围（已决策：选 A）

**决策（2026-12-18）：选 A。** `-v` 在现有统计行上追加 `provider` / `ts` / `ttft` / `elapsed` / `status`，计时统一在 CLI 层，不改动 `provider` 包任何结构。

A 的最终范围（已锁定）：

| 项 | 决定 |
|---|---|
| 输出开关 | 仍由 `-v` 控制，不做默认常开 |
| 输出位置 | 仅 stderr，改写现有那一行，不新增行、不新增 flag |
| 新增字段 | `provider` / `ts` / `ttft` / `elapsed` / `status` |
| TTFT | 仅流式输出；非流式不出现该字段（不填 0） |
| TTFT 判定 | 流式循环中 `recv.Text != ""` 首次命中，用独立布尔 + 时间戳 |
| Status | 三态字符串 `ok` / `error` / `cancelled`，本版不引入枚举（D2 仍开放） |
| 实现拆分 | 抽成单轮 `recordRequest(...)` 函数，便于 V0.5 `chat` 每轮复用，避免计时逻辑重复 |
| 明确不做 | JSONL、`~/.kraken/usage.jsonl` 落库、`krai usage` 子命令、TTY 默认开（均按 AGENTS.md §6.3） |

**连同 V0.3 一并处理的已声明缺口**（已决策：并入）：

- `krai version` 子命令（AGENTS.md §3/§15 与 README 已声明，代码缺失）。
- 非流式路径的 `FinishReason` 截断提示（流式已有，非流式目前直接输出正文、不检查）。

**未选方案保留记录**

| 选项 | 内容 | 未被选原因 |
|---|---|---|
| B | A + `--trace` 单行 JSON 输出 | 当前无机器消费场景，且处在 §6.3 边界；A 的字段结构可直接复用于 B，属后续增量 |
| C | B + `~/.kraken/usage.jsonl` 落库 + `krai usage` 子命令 | 与 AGENTS.md §6.3 直接冲突，需独立版本评估 |

**已形成的设计判断**

- 计时**统一在 CLI 层**做，不给 `provider.Response` 加 `Duration` 字段。理由：`time.Now()` 属观测职责，provider 只负责协议翻译；且流式下「耗时」有 TTFT 与 total 两种含义，单一 `Duration` 必然歧义。
- TTFT（首段文本到达时间）比总耗时更有价值，应优先采集。
- 交互式对话（V0.5）后续实现：新包承载多轮循环，复用 `Request.Messages` 累积历史，流式时需累积本轮 assistant 全文；会话持久化用 `~/.kraken/sessions/*.json`，不引 SQLite、不引 TUI，且每轮复用同一 `recordRequest` 输出统计。

### D2. 错误类别的实现方式

现状是**字符串约定**（`ask: config:` / `ask: provider:` / `ask: warn:`），编译器不保证。

| 选项 | 内容 | 评价 |
|---|---|---|
| 保持现状 | 字符串前缀 | 简单，但新增调用点易漏标 |
| 引入 `ErrorKind` 枚举 | 跨包改造 `error` 契约 | 类型安全，属架构调整，建议与 D1 合并考虑 |

**关联**：D1 的 `status` 字段本质就是错误类别。D1 已决定 V0.3 先写三态字符串 `ok/error/cancelled`，**不引入枚举**；枚举化保留为后续独立评估项。

### D3. V0.2 是否合并到 master

| 选项 | 说明 |
|---|---|
| 本地合并 | `git merge --no-ff dev/v0.2`，保留分支历史 |
| GitLab MR | 有变更记录与 review，团队仓库推荐 |

### D4. V0.3 主题选择

| 候选 | 内容 | 复杂度 |
|---|---|---|
| **可观测性** | D1 的追踪落地 | 中 |
| 上下文文件 | `krai ask -f main.go "解释这个函数"` | 低 |
| 多轮会话 | `krai chat` 交互模式 | 中 |
| MCP 工具调用 | 接入 MCP 协议 | 高 |
| Agent 模式 | 多步规划与工具编排 | 高 |

**倾向**：先做「可观测性」（承接 D1），再做「上下文文件」（低复杂度、立刻改善日常使用）。MCP 与 Agent 会显著改变架构，值得单独版本周期。

### D5. `make check` 的工具链绑定方式

现状：Makefile 用裸 `gofmt`/`go`，依赖 shell `PATH`。当前 shell 中不含 mise 管理的 Go 1.27.1，直接 `make check` 会失败，需 `mise exec go@1.27.1 -- make check`。

| 选项 | 说明 |
|---|---|
| `mise activate zsh` 写入 `~/.zshrc` | 永久生效，推荐 |
| Makefile 内改用 `mise exec` 包装 | 不依赖用户 shell 配置，但 Makefile 与 mise 耦合 |
| 保持现状并文档注明 | 成本最低 |

### D6. Model Registry 参数校验的默认值语义（已决策：保持现状）

V0.4 已落地 `-s`（system_instruction）与 `--stream`（stream）两个显式参数的本地校验。
`MaxTokens` / `Temperature` 尚未纳入校验，原因是它们当前由 CLI 填默认值，无法区分「用户显式指定」与「默认值」。

| 选项 | 内容 | 评价 |
|---|---|---|
| 保持现状（默认值放行） | 仅校验 `-s` / `--stream` | 已实现，零误伤 |
| 默认值不再内置 | CLI 不填默认，仅当用户显式传参时才带上 | 语义最清晰，但需改 CLI 与既有测试 |
| 三态区分「默认值」 | 注册表为参数增加「默认值」标记 | 复杂度高，收益有限 |

**决策（2026-12-24）：保持现状。** 仅校验 `-s` / `--stream`；`MaxTokens` / `Temperature` 暂不纳入校验，待注册表填充真实能力后再按需决策。

### D7. `-f` 文件上下文的版本归属（已决策：并入 V0.5）

原「V0.4 Context」主题被 Model Registry 顶替，`-f` 文件上下文未随 V0.4 实现。
**决策（2026-12-21）：并入 V0.5**，与 Chat / function call 一起做。现有 `Message` / `Request.Messages` 已支持多消息，上下文组装可复用，无需改动 Provider 协议层。

---

## 四、已知限制（设计上有意为之）

| 限制 | 依据 |
|---|---|
| 不做第三方聚合服务，只直连官方 API | 用户明确要求 |
| 不做统一抽象层，各 provider 内部消化协议差异 | 简单优先 |
| 依赖仅 `yaml.v3` | 最小依赖 |
| 流式中断后已输出内容不回滚 | 设计选择，已写入 CHANGELOG |
| 无缓存 | 避免隐式行为，简单优先 |
| 无 MCP / Agent Runtime | V0.2 明确不做 |

---

## 五、安全与仓库卫生核查

| 项 | 状态 |
|---|---|
| `config.yaml` 被 `.gitignore` 排除 | 未被跟踪 |
| 编译产物 `/krai` 被排除 | 未被跟踪 |
| 密钥仅经请求头传递（Gemini `x-goog-api-key`） | 有测试断言 |
| 密钥不出现在 URL query | 有测试断言 |
| 错误信息不打印密钥 | 无相关代码路径 |
| `sessions/`、`*.log` 已排除 | 已排除 |

---

## 六、下一步建议

> 更新于 2026-12-24，V0.4 收尾已完成并提交。

1. ~~V0.4 收尾 —— 参数常量补齐~~（已完成）。
2. ~~V0.4 收尾 —— `thinking` 参数落地~~（已完成）。冒烟确认：`kimi-k3-1-pro-261024` 始终思考、不使用 thinking 参数；ark 侧 thinking 是对象 `{"type":"enabled"}` 而非字符串。已把 kimi 的 thinking 登记为 unsupported，`MarshalJSON` 做字符串→对象转换，`contentText` 兼容 content 数组。
3. ~~D6 正式落笔~~（已完成：保持现状）。
4. **V0.5 主线（新分支 `dev/v0.5`）**：Chat + function call + `-f` 文件上下文（D7 已决策并入）。
   - ~~前置：`Role` 补 `tool`/`system`、`Response` 补 `ToolCalls`、CLI 抽离 Application 层~~（已完成，提交 `c01fef0`）。
   - 主线：工具声明 → 调用解析 → 执行循环。
   - 追加：`thought` 思考内容展示（kimi 深度思考响应；V0.4 已做 content 数组兼容、暂忽略 thought，展示逻辑放本版）。

---

## 七、审查结论（2026-12-18）

对照代码逐项核实后的结论，作为后续开发的基线：

| 分类 | 内容 |
|---|---|
| 已实现可用 | 配置加载与启动期校验、环境变量优先密钥、OpenAI/Ark/Gemini 非流式、SSE 共享解析、流式输出与 `--stream`、`-v` token 用量、`models`、`help`、退出码 `0/1/2`、错误类别前缀 |
| 部分实现 | ① 截断提示仅流式路径有，非流式未检查 `FinishReason`；② `Temperature` 字段已存在但 CLI 无入口；③ 错误类别为字符串约定（D2） |
| 未实现 | `version` 子命令、任何请求可观测性（Provider/TTFT/Elapsed/Status/Timestamp）、`-f` 文件上下文、`chat`/`sessions`、MCP、Tool Calling、Agent |
| 规划中 | V0.3 Observability、V0.4 Context、V0.5 Chat、V0.6 MCP、V0.7 Agent、V0.8 AI Infra 场景 |

架构兼容性判断：

- 现有 `Message` / `Request.Messages` 已支持多消息，多轮对话与上下文组装可复用，无需改动 Provider 协议层。
- 后续扩展存在两处需随版本增量处理：`Role` 缺少 `tool`/`system`（供 Tool Calling、Agent 回填使用），`Response` 缺少 `ToolCalls` 字段；本阶段不提前添加。
- 风险点：CLI 目前是单体，承载 Chat/MCP 前需在 V0.4–V0.5 抽离 Application 层职责。
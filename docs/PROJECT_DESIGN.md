# Kraken LLM --- 项目设计文档

> 文档定位：项目总体设计（Project Design）
>
> 项目名称：Kraken LLM\
> 主要语言：Go\
> 当前形态：独立 CLI\
> 目标形态：Core Engine + CLI + Go SDK + HTTP API\
> 上游集成目标：`kraken-ai-platform`
>
> 本文描述目标架构、模块职责、接口边界和演进路线。规划内容不代表已经实现；实际实现状态以代码和
> `../PROGRESS.md` 为准。

------------------------------------------------------------------------

## 1. 项目定位与目标

### 1.1 项目定位

Kraken LLM 是一个面向 AI 工程场景的轻量级、可扩展 LLM
核心引擎。它既能作为独立命令行工具使用，也能通过 Go SDK 或 HTTP API
被其他应用集成。

它不应只是一个 CLI 对模型 API 的薄封装，也不应演变成承担所有业务流程的
AI Infra 平台。

核心定位：

-   **独立使用**：开发者可以通过 CLI 管理模型、进行单轮提问和交互式
    Chat。
-   **可嵌入**：Go 项目可以通过 SDK
    复用模型注册、Provider、会话和上下文能力。
-   **可服务化**：通过 HTTP API 向其他进程或语言提供统一的模型调用能力。
-   **可扩展**：逐步支持 Skill、MCP 和受控 Agent 能力。
-   **平台协作**：为 `kraken-ai-platform` 提供通用 AI
    能力，不承载平台特有的任务生命周期和 AI Infra 业务逻辑。

### 1.2 核心目标

1.  直接调用模型厂商公开、正式授权的 API。
2.  支持多个 Provider 和模型，支持别名、默认模型及便捷切换。
3.  支持流式和非流式模型调用。
4.  支持精确到模型版本的请求参数能力定义和校验。
5.  支持交互式 Chat、多轮上下文和会话管理。
6.  支持 Skill 的发现、安装、检查和后续加载。
7.  提供稳定的 Go SDK 和可选 HTTP API。
8.  为后续 MCP、Agent Runtime 和 AI Infra 自动化场景预留清晰扩展边界。

### 1.3 非目标

Kraken LLM 不负责：

-   替代模型厂商或充当模型 API 中转平台代理。
-   提供模型训练、微调或 GPU 资源调度平台。
-   承担 `kraken-ai-platform` 的业务任务编排、任务状态机和任务持久化。
-   一开始就实现复杂多 Agent、自主规划或无限循环执行。
-   绕过模型厂商的鉴权、套餐、速率限制或订阅限制。
-   将未经授权的 IDE 内部接口包装为正式 Provider。

------------------------------------------------------------------------

## 2. 与 kraken-ai-platform 的关系

### 2.1 双项目职责边界

两个项目应保持独立演进，通过稳定接口协作。

  --------------------------------------------------------------------------------
  能力                       kraken-llm               kraken-ai-platform
  -------------------------- ------------------------ ----------------------------
  Provider 与模型厂商协议    负责                     不重复实现

  模型别名和模型能力注册     负责                     通过 SDK/API 选择模型

  模型请求 Body 构建         负责                     提供业务级选项

  流式/非流式生成            负责                     消费结果

  通用 Chat 会话能力         提供基础能力             管理平台业务会话或任务关联

  Skill 格式解析与安装       提供通用能力             管理平台需要的 Skill
                                                      发布和授权策略

  MCP 通用客户端能力         后续提供                 配置平台业务工具和权限

  AI Infra 诊断流程          不负责具体业务流程       负责

  任务生命周期、重试、审计   不负责平台业务状态       负责

  Kubernetes、GPU、Linux     不内置具体平台业务实现   负责集成和编排
  诊断工具                                            

  用户、租户、RBAC           不定义平台身份体系       负责
  --------------------------------------------------------------------------------

基本原则：**kraken-llm 提供通用 AI 引擎能力，kraken-ai-platform
负责业务编排和领域能力。**

### 2.2 推荐集成方式

按场景选择，不要求只有一种接入方式。

#### 方式 A：Go SDK（平台首选）

当 `kraken-ai-platform` 与 `kraken-llm` 都是 Go
项目，且部署在同一进程或可直接依赖 Go module 时，优先使用 SDK。

优点：

-   无额外 HTTP 网络开销。
-   类型安全，接口和错误可在编译期发现。
-   便于传递 `context.Context`、取消信号和流式事件。
-   不需要额外部署一个模型服务。

约束：

-   SDK 只暴露稳定的公共 API，不暴露 `internal` 包。
-   SDK 不应把 CLI 的终端交互逻辑带入平台。
-   SDK 不负责平台任务持久化、租户权限和业务审计。
-   应控制公开接口的兼容性，避免频繁破坏调用方。

#### 方式 B：HTTP API（独立服务或跨语言集成）

当模型能力需要独立部署、多个服务共享，或调用方不是 Go 项目时，使用 HTTP
API。

典型场景：

-   `kraken-llm` 作为独立服务运行。
-   多个内部服务共享模型调用入口。
-   调用方使用 Python、Java 或其他语言。
-   需要将模型凭证集中保存在服务端。

HTTP API 是 SDK 的另一种传输入口，底层复用同一 Core Engine，不单独实现
Provider 逻辑。

#### 方式 C：CLI（开发者独立使用）

CLI 是面向人的交互入口，适合本地开发、排障、文章写作和快速验证。

平台不应通过启动子进程、拼接命令行参数的方式调用 CLI 作为常规集成手段。

### 2.3 目标架构

``` text
                  Developer / User
                         |
                         v
                   krai CLI
                         |
                         v
+----------------------------------------------------+
|                  kraken-llm Core                   |
|                                                    |
|  Model Registry     Provider Manager               |
|  Request Builder    Conversation / Session         |
|  Context Manager    Skill Manager                  |
|  (future) MCP Client / Agent Runtime                |
|                                                    |
+-------------------------+--------------------------+
                          |
             +------------+-------------+
             |                          |
             v                          v
       Model Providers             Local Resources
             |                    Skills / Sessions
             v
    Official Model APIs
 Gemini / OpenAI / Ark / ...

             ^                          ^
             |                          |
       Go SDK API                 HTTP API Server
             |                          |
             +------------+-------------+
                          |
                          v
                 kraken-ai-platform
                          |
             +------------+-------------+
             |            |             |
             v            v             v
        Task Engine   AI Infra Tools   Audit/Policy
```

以上为目标结构。当前实现阶段不要求一次性创建所有模块或服务。

------------------------------------------------------------------------

## 3. 架构分层与模块职责

### 3.1 Core Engine

Core Engine 是项目的核心，不依赖 CLI、HTTP Server 或
`kraken-ai-platform`。

负责：

-   加载和解析模型配置。
-   解析模型别名并选择 Provider。
-   查询模型能力并验证请求参数。
-   构建 Provider 请求。
-   调用模型并处理响应。
-   提供可选流式调用能力。
-   提供通用会话和上下文能力。
-   提供 Skill 元数据解析和管理能力。

不负责：

-   终端 UI 和命令行参数解析。
-   HTTP 路由和 HTTP 状态码映射。
-   平台用户、租户和业务权限。
-   平台任务状态、调度和持久化。
-   自动执行不可信 Skill 中的脚本或命令。

### 3.2 CLI Layer

CLI 负责：

-   命令和参数解析。
-   用户输入和终端交互。
-   Chat REPL 和斜杠命令。
-   输出渲染、退出码和 Ctrl+C 处理。
-   调用 Core Engine 的公共接口。

CLI 不直接构建厂商 API Body，不复制模型能力规则。

### 3.3 SDK Layer

SDK 为 Go 应用提供稳定入口。

建议公共 API 的方向（示意，实施时以真实类型为准）：

``` go
type Client interface {
    Generate(ctx context.Context, req *Request) (*Response, error)
    OpenStream(ctx context.Context, req *Request) (Stream, error)
    Models() ModelRegistry
}
```

可根据实际需求增加 Chat/Session
能力，但不要一开始把所有内部组件都暴露为公共接口。

SDK 设计要求：

-   接受调用方传入的 `context.Context`。
-   错误类型稳定且可判断。
-   流式接口支持关闭和取消。
-   不依赖终端标准输入输出。
-   不隐式读取调用方工作目录中的配置。
-   支持显式传入配置或已构建的 Engine。
-   公开 API 做兼容性管理。

### 3.4 HTTP API Layer

HTTP Server 只负责协议适配：

-   HTTP 路由和请求解码。
-   请求校验与认证接入点。
-   调用 Core Engine。
-   流式响应转发（例如 SSE）。
-   错误映射、请求 ID 和访问日志。
-   优雅启动与关闭。

HTTP Handler 不应复制 Provider 逻辑、模型能力判断或会话核心规则。

HTTP API 初期只暴露必要能力，例如：

-   `GET /v1/models`
-   `POST /v1/chat/completions` 或项目自定义的生成接口
-   `POST /v1/chat/sessions`
-   `GET /healthz`

具体 API 形态需在实现前确定；不要在没有兼容性需求时同时实现多套 OpenAI
兼容端点。

### 3.5 Provider Layer

Provider 负责厂商协议差异：

-   鉴权。
-   请求 Body 构建。
-   HTTP 请求。
-   响应解析。
-   SSE 解析。
-   Token Usage。
-   厂商错误转换。
-   厂商特有字段和内容块的无损保留。

Provider 不负责：

-   CLI 输出。
-   会话持久化。
-   Skill 管理。
-   平台任务编排。
-   Kubernetes 等业务工具执行。

当前基础接口应以代码为准。现有流式可选接口设计继续保留，不强制所有
Provider 实现流式能力。

------------------------------------------------------------------------

## 4. 模型注册与请求参数能力

### 4.1 模型别名

用户不应每次都查配置文件并输入冗长的上游模型 ID。

配置将用户使用的别名与真实 API Model ID 分开：

``` yaml
default_model: gemini-flash

providers:
  gemini:
    type: gemini
    api_key: ${GEMINI_API_KEY}

  ark:
    type: openai
    base_url: ${ARK_BASE_URL}
    api_key: ${ARK_API_KEY}

models:
  gemini-flash:
    provider: gemini
    model: gemini-2.5-flash
    capability: gemini-2.5-flash

  doubao-lite:
    provider: ark
    model: doubao-seed-2-0-lite-260428
    capability: doubao-seed-2-0-lite-260428
```

字段含义：

-   `gemini-flash`：CLI/SDK 使用的模型别名。
-   `provider`：选择协议实现。
-   `model`：实际传给上游 API 的模型 ID。
-   `capability`：关联精确模型版本的能力定义。

### 4.2 模型选择优先级

建议统一优先级：

1.  本次命令或 API 请求显式指定的模型。
2.  环境变量 `KRAKEN_MODEL`（适用于 CLI 默认选择）。
3.  配置文件 `default_model`。
4.  未配置时返回清晰错误。

SDK 调用应优先使用调用方显式传入的模型或 Client 默认值，不应无条件继承
CLI 环境变量。

### 4.3 CLI 命令

``` bash
krai models
krai models list
krai models show doubao-lite
krai models search gemini

krai ask -m gemini-flash "分析这个错误"
krai chat -m gemini-flash
```

模型列表展示别名、Provider 和真实模型 ID；`models show`
展示模型能力和默认参数。

### 4.4 精确模型版本能力

不能只按 Provider
或模型家族推断参数能力。不同版本即使名称相近，也可能支持不同参数、枚举值、默认值和内容格式。

能力定义至少需要表达：

-   参数是否支持。
-   支持状态是否未知。
-   允许值。
-   默认值。
-   Provider/API 字段映射。
-   参数约束。
-   适用的 API 类型。
-   特殊模型行为。

建议把能力状态区分为：

-   `supported`：已确认支持。
-   `unsupported`：已确认不支持。
-   `unknown`：尚未确认，不应假设支持。

例如 `thinking`、`reasoning_effort`、`service_tier` 等不能视为所有
Provider
都通用的标准参数。实际字段映射和枚举值必须依据精确模型版本及对应 API
文档维护。

### 4.5 请求构建和校验

请求处理流程：

``` text
CLI / SDK / HTTP Request
          |
          v
Resolve Model Alias
          |
          v
Load Exact Model Capability
          |
          v
Validate User Options
          |
          v
Apply Defaults
          |
          v
Provider + API-specific Body Builder
          |
          v
Official Model API
```

要求：

-   在发送网络请求前尽可能发现不支持的参数和值。
-   对 `unknown` 能力采取明确策略，不静默推断。
-   仍需处理上游返回的 400 等参数错误。
-   通用请求结构不应强迫所有厂商字段完全一致。
-   API 类型（如 Chat/Responses）与模型能力分开描述。
-   加密或特殊 reasoning
    内容块需要按协议原样保留和回传，不能随意转成普通文本。
-   特殊 API 限制应由 API-specific builder 处理，而不是散落在 CLI 中。

------------------------------------------------------------------------

## 5. Interactive Chat 与 Conversation

### 5.1 目标

提供交互式 Chat：

``` bash
krai chat
krai chat -m gemini-flash
```

交互示意：

``` text
Kraken Chat
Model: gemini-flash
Type /help for commands, /exit to quit.

You> 帮我分析这个 Pod 为什么 Pending
Kraken> 我们先检查调度事件和资源请求...

You> /model doubao-lite
Switched to doubao-lite

You> 继续分析刚才的问题
Kraken> ...
```

### 5.2 第一阶段能力

-   连续多轮对话。
-   流式输出。
-   模型指定和会话内切换。
-   `/help`、`/exit`、`/clear`、`/model`。
-   会话历史保存和恢复。
-   Ctrl+C 优雅取消当前请求或退出。
-   上下文超限时明确提示，不静默丢弃历史。

### 5.3 会话持久化

第一阶段可采用 JSON 文件：

``` text
~/.kraken/
  sessions/
    <session-id>.json
```

保存 Session ID、模型别名、创建/更新时间和消息历史。API Key
等凭证不得写入会话文件。

跨模型切换时需要明确处理消息兼容性：普通文本历史可以按统一消息结构传递；Provider
特有的多模态、工具调用或 reasoning
内容块必须保留协议所需结构，无法安全转换时应提示或建立新会话，不能静默破坏上下文。

### 5.4 Chat 与平台会话的边界

CLI Chat 的本地会话存储不应成为平台业务会话数据库。

`kraken-ai-platform` 可以通过 SDK
使用无状态生成接口，也可以传入自己的对话历史；如果需要使用平台级会话，应由平台负责会话
ID、租户隔离、权限、审计和持久化。Core Engine
可提供通用会话组件，但不强制平台采用本地 JSON 存储。

------------------------------------------------------------------------

## 6. Skill Manager

### 6.1 目标

Skill
是可复用的工作流程和领域指引。第一阶段先实现安装、发现、检查和卸载，不将
Skill 安装等同于执行 Skill。

命令建议：

``` bash
krai skill list
krai skill install ./my-skill
krai skill install <git-url>
krai skill inspect <name>
krai skill remove <name>
```

### 6.2 安装目录

默认用户级目录：

``` text
~/.kraken/
  config.yaml
  skills/
    k8s-troubleshooting/
      SKILL.md
      references/
      scripts/
```

后续可支持项目级 Skill 目录，但需要明确优先级和信任策略。

### 6.3 第一阶段范围

-   从本地目录安装。
-   从 Git 仓库安装。
-   检查 `SKILL.md` 是否存在。
-   解析并校验必要元数据。
-   列出已安装 Skill。
-   查看 Skill 详情。
-   卸载 Skill。
-   处理重名、覆盖和版本冲突。
-   安装来源、版本或 commit 信息可追踪。

### 6.4 安全边界

-   安装 Skill 不自动运行其中脚本。
-   Skill 内容、文档、示例和脚本均视为不可信输入。
-   不执行 Skill 中写出的 Shell 命令。
-   不因 Skill 指令而自动扩大文件、网络或系统访问权限。
-   Git 安装需要校验来源和目标路径，防止路径穿越。
-   卸载和覆盖只能影响 Kraken 管理的 Skill 目录。
-   后续执行 Skill 时仍需由 Agent Runtime 和权限策略控制。

### 6.5 与 kraken-ai-platform 的集成

通用 Skill 格式解析、校验和安装能力可由 Core/SDK 提供；平台自己的 Skill
来源、租户授权、发布审批、版本分发和运行审计由 `kraken-ai-platform`
负责。

不要让 `kraken-llm` 假设平台只有一个全局 Skill 目录。

------------------------------------------------------------------------

## 7. Context、MCP 与 Agent 的后续扩展

### 7.1 Context Manager

负责显式文件输入、路径校验、文件类型识别、大小限制、敏感文件过滤和上下文组装。

第一阶段只读取用户明确指定的文件，不自动扫描整个用户目录或项目。文件内容属于不可信数据，不能覆盖系统规则，也不能授权执行命令。

### 7.2 MCP Client

后续提供通用 MCP 客户端能力：

-   Server 连接和生命周期管理。
-   工具发现与调用。
-   超时和取消。
-   工具结果转换。
-   工具调用 ID 关联。

优先采用成熟 Go
SDK，不重复手工实现完整协议。默认只读；写操作需要明确授权。

### 7.3 Agent Runtime

Agent Runtime 负责有限、可控的模型工具调用循环：

-   模型工具调用决策。
-   权限检查。
-   工具执行。
-   结果反馈模型。
-   最大迭代次数和工具调用次数限制。
-   超时、取消和审计。

第一版不做多 Agent 协作、无限循环、自主长期运行或分布式 Agent 调度。

### 7.4 平台业务编排边界

`kraken-ai-platform`
应拥有业务任务生命周期、任务状态、重试策略、租户权限和审计。即使未来
`kraken-llm` 提供 Agent Runtime，也不应自动接管平台的业务任务调度系统。

平台可以选择调用底层 Generate/Chat/Tool Calling
能力，也可以在经过接口评估后调用通用 Agent Runtime。

------------------------------------------------------------------------

## 8. 安全、配置与可观测性

### 8.1 凭证管理

-   API Key 优先通过环境变量或安全凭证注入。
- 本地配置文件加入 `../.gitignore`，示例文件只能放占位符。
-   不在 URL、日志、错误或会话文件中泄漏密钥。
-   HTTP Server 模式下凭证保存在服务端，不返回给客户端。

### 8.2 API Server 安全

HTTP API 不应默认监听公网并开放无认证访问。

至少需要设计：

-   监听地址和 TLS 部署策略。
-   API 认证接入点。
-   请求大小限制。
-   请求超时和并发限制。
-   速率限制接入点。
-   CORS（仅在确有浏览器调用需求时启用）。
-   健康检查与优雅关闭。
-   敏感字段脱敏。

平台内网调用也应由平台身份和网络策略保护，不能把"内网"视为无需认证。

### 8.3 请求可观测性

基础观测字段：

-   Request ID。
-   Provider。
-   Model Alias 和实际 Model ID。
-   开始时间、总耗时。
-   TTFT（仅适用于流式且收到首段非空文本的请求）。
-   Status（ok/error/cancelled）。
-   Input/Output/Total Tokens（上游提供时）。

正文输出与诊断信息分离。CLI 正文到 stdout，诊断信息到 stderr。HTTP
模式应使用结构化日志和请求 ID。

不要默认持久化完整 Prompt、响应正文或敏感文件内容。

------------------------------------------------------------------------

## 9. 配置和部署形态

### 9.1 CLI 本地配置

建议默认配置目录：

``` text
~/.kraken/
  config.yaml
  sessions/
  skills/
  cache/
```

实际配置文件字段应在实现时与现有 `../internal/config` 结构兼容演进。

### 9.2 三种运行形态

  形态           入口                             典型用途
  -------------- -------------------------------- ------------------------
  CLI            `krai ask/chat/models/skill`   个人开发和排障
  SDK Embedded   Go `Client` / `Engine`           Go 服务直接复用
  HTTP Server    `krai serve`                   多服务共享或跨语言调用

三种形态共享 Core Engine、Model Registry 和 Provider 实现。

### 9.3 SDK 与 HTTP 的选择原则

-   同语言、同进程、需要低开销：优先 SDK。
-   跨进程、跨语言、独立部署：使用 HTTP API。
-   人工操作、脚本和本地调试：使用 CLI。

不建议 `kraken-ai-platform` 通过 shell 调用 CLI 作为正式集成方式。

------------------------------------------------------------------------

## 10. 建议代码结构

以下是目标方向，不要求一次性创建所有目录。应优先适配当前项目结构，避免为了符合图示而大规模重构。

``` text
cmd/
  kraken/
    main.go

internal/
  app/                 # Core Engine 组装和生命周期
  config/
  model/               # 模型别名、Registry、能力定义和校验
  provider/
    gemini/
    openai/
  request/             # 通用选项归一化与 API-specific Body 构建
  conversation/        # 通用消息和会话逻辑
  context/             # 文件上下文
  skill/               # Skill 解析、校验、安装和注册
  cli/                 # CLI 命令与交互
  httpapi/              # HTTP Handler 和 Server 适配
  mcp/                  # 后续
  agent/                # 后续

pkg/
  kraken/               # 稳定 Go SDK 公共 API（具体命名可评估）

api/
  openapi.yaml          # HTTP API 稳定后维护

configs/
  config.example.yaml

docs/
  PROJECT_DESIGN.md
  decisions/
```

重要约束：

-   `internal` 中的实现细节不作为外部 SDK 契约。
-   SDK 只暴露经过评估的稳定接口。
-   HTTP API 与 SDK 调用同一个 Core Engine。
-   CLI、HTTP Handler 不应直接调用具体 Provider 实现。
-   不提前创建没有实际职责的空包。
-   如现有项目已存在相应包，应先评估复用，不要重复定义。

------------------------------------------------------------------------

## 11. CLI 命令规划

CLI 采用 `github.com/spf13/cobra` 组织命令树。短命令为日常入口，旧命令名通过
Cobra 的 `Aliases` 保留兼容，帮助信息只展示短命令主名，不重复刷屏。

``` bash
krai
├── ask                          # 单次问答（--stream 流式）
├── chat                         # 交互式多轮对话
├── ls                           # 模型列表（别名：models）
├── ver                          # 版本信息（别名：version）
└── sk                           # Skill 管理（别名：skill）
    ├── ls                       # 列出 Skill（别名：list）
    ├── add                      # 安装 Skill（别名：install）
    ├── show                     # 查看 Skill 详情（别名：inspect）
    ├── lint                     # 静态校验 Skill
    └── audit                    # 需求审计 Skill
```

### 11.1 旧命令兼容

| 新命令 | 旧命令（兼容别名） |
|---|---|
| `krai ls` | `krai models` |
| `krai ver` | `krai version` |
| `krai sk` | `krai skill` |
| `krai sk ls` | `krai skill list` |
| `krai sk add` | `krai skill install` |
| `krai sk show` | `krai skill inspect` |
| `krai sk lint` | `krai skill lint` |
| `krai sk audit` | `krai skill audit` |

`krai sk audit <name> <requirement-file>` 的位置参数顺序与用法不变，需求文件
支持位置参数、`-f`、`--input` 三种等价形式。

### 11.2 全局参数

``` bash
-c, --config   path to config file（默认 config.yaml）
-m, --model    model name from config（默认 default_model）
-v, --verbose  print request observability to Stderr
```

通过根命令 `PersistentFlags` 管理，对所有子命令生效。子命令只声明自己的
专属参数（如 `--dir`、`--stream`、`--session`、`--format`、`--output`）。

### 11.3 退出码映射

Cobra 默认把任何错误统一映射为退出码 1，无法满足语义化退出码需求。CLI 定义
统一的 `exitError{code int}` 类型：命令回调 `RunE` 返回它时，由根执行包装层
提取退出码；Cobra 自身的参数解析错误（未知命令、未知 flag、参数个数错误）
统一映射为退出码 2（用法错误）。

| 退出码 | 含义 |
|---|---|
| 0 | 成功（audit 中表示无阻塞问题） |
| 1 | 运行失败；audit 中表示存在 missing/conflict |
| 2 | 用法或配置错误 |
| 3 | audit 执行失败（模型调用失败、解析失败、审计执行失败） |

### 11.4 分层约束

Cobra 命令回调只负责：读取 flag → 校验参数 → 调用 `Application` 业务层 →
把返回的退出码包装成 `exitError`。不把 Provider / Config / Skill / Audit 的
业务逻辑写进命令回调，保持 CLI 与业务层分离。

### 11.5 未来规划（尚未实现）

``` bash
krai models list
krai models show <alias>
krai models search <keyword>
krai skill remove <name>
krai serve
```

命令按阶段逐步实现。未实现的命令不要先放置空壳。

------------------------------------------------------------------------

## 12. 版本路线图与实施顺序

路线图需要兼顾现有代码基线和未来平台复用能力。版本编号可以在实施时根据当前发布情况调整。

  -----------------------------------------------------------------------------------------------------------------
  阶段              主题              主要交付                                           状态
  ----------------- ----------------- -------------------------------------------------- --------------------------
  V0.1              Minimal LLM       配置、Provider、ask、models                        已完成（以当前代码为准）
                    Client                                                               

  V0.2              Streaming         流式输出、Gemini、OpenAI 兼容流式                  已完成（以当前代码为准）

  V0.3              Observability     Provider、TTFT、耗时、状态、用量                   按 PROGRESS.md 核实

  V0.4              Model Registry    模型别名、默认模型、能力定义、参数校验、模型详情   待实施

  V0.5              Interactive Chat  REPL、多轮历史、会话持久化、模型切换               待实施

  V0.6              Skill Manager     本地/Git 安装、检查、列表、卸载                    待实施

  V0.7              Context & File    显式文件上下文                                     待实施
                    Input                                                                

  V0.8              Core SDK          稳定 Go 公共 API、嵌入式调用示例                   待实施

  V0.9              HTTP API          HTTP Server、流式 API、认证接入、健康检查          待实施

  V1.0              Platform          `kraken-ai-platform` SDK/API 集成验证              待实施
                    Integration                                                          

  V1.x              MCP Client        MCP Server 连接、工具发现和调用                    远期

  V1.x              Agent Runtime     受控工具调用循环和权限控制                         远期
  -----------------------------------------------------------------------------------------------------------------

### 12.1 依赖关系

``` text
现有 Provider / Streaming 基线
             |
             v
       V0.3 Observability
             |
             v
       V0.4 Model Registry
             |
             +------------------+
             |                  |
             v                  v
       V0.5 Interactive Chat   V0.6 Skill Manager
             |                  |
             +--------+---------+
                      |
                      v
              V0.7 Context
                      |
                      v
                V0.8 Core SDK
                      |
                      v
                V0.9 HTTP API
                      |
                      v
             V1.0 Platform Integration
                      |
                      v
              MCP Client / Agent
```

Chat 与 Skill Manager 在核心边界明确后可以并行开发，但不应把 Skill
安装和 Skill 执行混为一谈。

### 12.2 每阶段验收原则

每个阶段都必须：

1.  先检查现有代码、测试和 Git 工作区。
2.  给出本阶段最小实现方案。
3.  明确本阶段不做什么。
4.  增加单元测试和必要的集成测试。
5.  不破坏已有 `ask`、`models` 和 Provider 行为。
6.  执行 `gofmt`、测试和静态检查。
7.  检查 Git diff。
8. 更新 `../PROGRESS.md`、`CHANGELOG.md` 和必要的使用文档。
9.  明确区分已实现、部分实现和规划能力。

------------------------------------------------------------------------

## 13. 测试策略

### 13.1 Core 与 Provider

-   使用 `httptest` 测试请求和响应。
-   测试模型参数映射、默认值和不支持参数。
-   测试 SSE 分片、EOF、错误和取消。
-   测试特殊内容块往返保留。
-   不依赖真实 API Key 或真实模型服务。

### 13.2 CLI

-   使用内存 stdout/stderr。
-   测试命令解析、退出码和错误输出。
-   测试 Chat 命令和斜杠命令。
-   避免单元测试依赖真实终端和网络。

### 13.3 SDK

-   提供最小嵌入式示例。
-   验证调用方可传入 Context、配置和模型选择。
-   验证流式关闭、取消和错误传播。
-   测试公开 API 的兼容性。

### 13.4 HTTP API

-   使用 `httptest` 测试路由、校验和错误映射。
-   测试流式断开和请求取消。
-   测试认证中间件接入点。
-   测试请求大小、超时和优雅关闭。

### 13.5 平台集成

在 `kraken-ai-platform` 中建立集成测试或示例，验证：

-   平台可通过 Go SDK 调用模型。
-   平台可指定模型别名和请求选项。
-   流式响应可被平台消费。
-   平台取消任务时可取消模型请求。
-   平台业务状态与 Kraken LLM 会话存储互不耦合。
-   API Key、Prompt 和响应内容不会进入不必要的日志。

------------------------------------------------------------------------

## 14. 开发规范与 Agent 工作流程

开始任何开发任务前：

1.  阅读本设计文档。
2. 阅读根目录 `../PROGRESS.md`。
3.  阅读 README 和 CHANGELOG。
4.  检查 Git 分支与工作区状态。
5.  检查真实代码和测试。
6.  确认规划与实现是否一致。

执行任务时：

-   先分析现有架构，再提出简要方案。
-   小步修改，避免无关重构。
-   不为了未来需求提前引入复杂抽象。
-   不新增不必要依赖。
-   不把规划能力标记为已实现。
-   未获授权不做大规模架构迁移。

完成任务后：

-   执行格式检查、静态检查和测试。
-   检查 Git diff。
- 更新 `../PROGRESS.md` 和 `CHANGELOG.md`。
-   确认 README 与真实功能一致。

文档职责：

  文档                  职责
  --------------------- ------------------------------------------------
  `PROJECT_DESIGN.md`   项目定位、总体架构、模块边界、接口方向和路线图
  `AGENTS.md`           AI Agent 开发约束、代码规范和工作流程
  `PROGRESS.md`         当前进度、已实现能力和技术决策
  `README.md`           项目介绍、安装和使用
  `CHANGELOG.md`        版本变更记录
  `docs/decisions/`     重要架构决策记录

------------------------------------------------------------------------

## 15. 关键架构决策摘要

1.  Kraken LLM 是可独立运行、可嵌入、可服务化的 Go LLM 核心引擎。
2.  CLI、Go SDK 和 HTTP API 共享同一 Core Engine。
3.  `kraken-ai-platform` 首选 Go SDK 集成；跨语言或独立部署场景使用 HTTP
    API。
4.  不通过 shell 调用 CLI 作为平台正式集成方式。
5.  Core Engine 不依赖 `kraken-ai-platform`，避免循环依赖。
6.  模型别名与真实 API Model ID 分离。
7.  模型能力按精确模型版本定义，不按家族盲目推断。
8.  Provider 负责厂商协议差异，上层不直接构建厂商 Body。
9.  Chat 的本地会话存储与平台业务会话分离。
10. Skill 安装与 Skill 执行分离；安装不自动执行脚本。
11. MCP 和 Agent 采用渐进式演进，默认只读、有限执行、显式授权。
12. 所有功能以测试和文档同步为交付条件。

**最终目标：构建一个轻量、可维护、安全、可观测的 Go LLM
核心引擎，既能通过 CLI 服务开发者，也能通过 SDK/API 成为
`kraken-ai-platform` 的通用 AI 能力底座。**
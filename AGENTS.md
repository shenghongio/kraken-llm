# AGENTS.md

# Kraken LLM — AI Agent 开发指南

> 本文档是 Kraken LLM 项目的长期开发规范、架构约束和技术路线。
>
> 开始任何开发任务前，必须先阅读本文档和项目根目录下的 `PROGRESS.md`。
>
> **本文档定义应该怎么开发，PROGRESS.md 定义目前已经开发到哪里。**
>
> 如果文档描述与实际代码不一致，以实际代码为准，并在确认后更新文档。

---

## 1. 项目定位

### 1.1 项目目标

Kraken LLM 是一个使用 Go 开发的轻量级、多模型 Provider AI CLI 工具。

项目不以简单封装模型 API 为最终目标，而是逐步构建一个面向 AI Infra 工程师的个人 AI 工程助手。

核心目标：

1. 直接调用各模型厂商的官方 API。
2. 支持多个 Provider 和模型，方便切换。
3. 支持非流式和流式模型调用。
4. 支持文件上下文和多轮对话。
5. 支持模型别名、默认模型和精确模型版本能力管理。
6. 支持交互式 Chat 和会话管理。
7. 支持 Skill 安装、校验和管理，并逐步实现按需加载。
8. 支持 MCP 协议，扩展外部工具能力。
9. 支持 Agent 模式，实现多步骤任务处理和工具编排。
10. 最终用于日常技术开发、问题排查、代码分析和技术文章编写。

### 1.2 主要使用场景

**场景一：技术问题分析**

```bash
kraken ask "分析这个 Kubernetes Pod 为什么启动失败"
```

**场景二：文件上下文分析**

```bash
kraken ask -f error.log "分析这段错误日志"
```

**场景三：多轮对话**

```bash
kraken chat
```

**场景四：代码分析**

```bash
kraken ask -f main.go -f config.go "分析当前项目的配置加载流程"
```

**场景五：MCP 工具调用**

通过 MCP 连接 Kubernetes、Filesystem 等工具，获取真实环境信息。

**场景六：Agent 自动化排查**

用户提出问题后，由 Agent 根据任务需要调用模型和工具，逐步收集证据并输出诊断结果。

### 1.3 项目定位边界

Kraken LLM 是一个 AI 工程助手，不是：

- 模型聚合平台代理。
- 复杂的模型网关。
- 通用工作流引擎。
- 一开始就引入多 Agent 的复杂框架。
- 依赖第三方 API 中转服务的模型客户端。

坚持轻量、可维护、可扩展的设计。

---

## 2. 核心开发原则

### 2.1 官方 API 优先

只通过模型厂商公开、正式授权的 API 接口调用模型。

优先支持：

- Google Gemini API
- OpenAI API
- 火山引擎 Ark API
- 后续其他提供正式 API 的模型服务

不实现：

- 未公开的 IDE 内部接口。
- 模拟浏览器登录获取模型权限。
- 绕过平台鉴权或订阅限制。
- 未经授权的第三方模型中转。

自定义 Go 客户端只是 API 调用客户端，不代表能够获得模型平台额外的订阅权益。

### 2.2 简单优先

不要为了未来可能出现的需求提前引入复杂抽象。

要求：

- 优先使用 Go 标准库。
- 控制第三方依赖数量。
- 不重复封装已有标准库能力。
- 不为单一功能引入大型框架。
- 不提前实现没有实际使用场景的抽象。
- 不随意增加 package、interface 和配置项。

### 2.3 Provider 协议隔离

不同模型厂商的请求和响应协议存在差异。

Provider 负责处理协议差异，CLI 和上层应用不应该直接处理厂商协议。

不要为了追求统一而把所有 Provider 强行改造成复杂的统一接口。

### 2.4 渐进式演进

项目采用分阶段开发。

每个版本必须：

1. 有明确的目标。
2. 控制代码改动范围。
3. 有对应单元测试。
4. 不破坏已有功能。
5. 更新 README、CHANGELOG 和 PROGRESS.md。
6. 明确标记已经实现与尚未实现的能力。

禁止一次性实现多个大型功能。

---

## 3. 当前技术基线

以下内容来自当前 PROGRESS.md，开发前需要再次检查代码确认。

| 项目 | 当前情况 |
|---|---|
| 语言 | Go |
| Go 版本 | 1.27.1，由 mise 管理 |
| 配置格式 | YAML |
| YAML 依赖 | gopkg.in/yaml.v3 |
| CLI | ask / models / version / help（以实际代码为准） |
| Provider | OpenAI 兼容协议、Gemini |
| 流式输出 | 已支持 |
| SSE | 已有共享解析器 |
| 测试 | 98 个测试函数，7 个包 |
| MCP | 尚未实现 |
| Agent Runtime | 尚未实现 |
| Chat | 尚未实现 |
| Model Registry / 模型别名 | 已实现基础（别名/API Model ID/能力分离、能力注册表、请求参数校验） |
| Skill Manager | 尚未实现 |
| 文件上下文 | 尚未实现 |

当前已完成 V0.1、V0.2、错误输出修正及 V0.3；V0.4 Model Registry 实施中。

不要因为本文档规划了某项功能，就认为代码中已经存在对应实现。

---

## 4. 核心架构

### 4.1 架构方向

项目后续采用分层设计，但不要求提前创建所有目录。

```text
                    User / Shell
                         |
                         v
                    CLI Layer
                         |
             +-----------+-----------+
             |           |           |
            ask         chat        agent
             |           |           |
             +-----------+-----------+
                         |
                         v
                  Application Layer
                         |
          +--------------+--------------+
          |              |              |
          v              v              v
     Context Manager  Conversation  Agent Runtime
          |              |              |
          +--------------+--------------+
                         |
             +-----------+-----------+
             |           |           |
             v           v           v
          Provider   MCP Client   Local Context
             |           |
             v           v
        Model APIs    MCP Servers
```

这是长期目标架构，不代表当前代码已经实现这些模块。

### 4.3 Model Registry

Model Registry 负责将用户可读的模型别名、实际 API Model ID 和精确模型版本能力关联起来。

三者必须分离：

- **模型别名（Name）**：用户在 CLI 中使用，例如 `gemini-flash`。
- **API Model ID（Model）**：实际发送给厂商 API 的模型标识，例如 `gemini-2.5-flash`。
- **模型能力（Capabilities）**：该精确模型版本及 API 类型支持的参数、取值、默认值和协议行为。

要求：

1. 模型别名由配置文件定义，CLI 不要求用户每次查询或记忆完整 API Model ID。
2. 支持 `default_model`，并允许命令行 `-m` 临时覆盖。
3. 能力必须按精确模型 ID / 版本及 API 类型定义，不得仅根据 Provider 或模型家族推断。
4. 能力至少区分 `supported`、`unsupported`、`unknown`；未知能力不得静默当作支持。
5. 参数定义应包含字段映射、允许值、默认值及必要约束；不同模型即使字段名称相同，也不能假设支持相同取值。
6. Provider 负责将通用调用选项转换成对应 API 的实际 Body；厂商专属字段不得伪装成所有 Provider 通用的标准参数。
7. 请求发送前进行本地能力校验；上游仍返回的参数错误应保留可诊断信息。
8. 模型能力资料必须有来源依据；未经核实的模型能力标记为 `unknown`，不能复制相近版本的定义。
9. 对加密 reasoning/thinking 内容，必须按 Provider 协议保留原始结构并完整往返传递，不得简单转成普通文本。
10. API 类型（例如 Chat / Responses）和模型能力共同决定请求参数；特殊 API 的限制应在对应协议实现中处理。

配置示意（字段以实际实现为准）：

```yaml
default_model: gemini-flash
models:
  gemini-flash:
    provider: gemini
    model: gemini-2.5-flash
    capabilities: gemini-2.5-flash
  doubao-lite:
    provider: ark
    model: doubao-seed-2-0-lite-260428
    capabilities: doubao-seed-2-0-lite-260428
```

模型能力注册表可以先使用 YAML 或 Go 定义；不要在没有实际维护需求前同时引入数据库和远程动态注册中心。

### 4.2 模块职责

**CLI**

负责：

- 命令和参数解析。
- 用户输入。
- 输出渲染。
- 退出码。
- 交互控制。
- 调用 Application 层。

**Provider**

负责：

- 模型 API 请求。
- 鉴权。
- 请求参数转换。
- 响应解析。
- 流式响应处理。
- Token Usage 获取。

不负责：

- 终端输出。
- 文件读取。
- 会话持久化。
- MCP 工具执行。
- Agent 任务规划。

**Context Manager**

负责：

- 文件上下文读取。
- 多文件内容组织。
- 上下文大小控制。
- 内容过滤。
- 上下文组装。

不负责模型 API 请求。

**Conversation**

负责：

- 多轮消息管理。
- 会话 ID。
- 消息历史。
- 会话持久化。
- 历史上下文加载。

**MCP Client**

负责：

- MCP Server 连接。
- 工具发现。
- 工具调用。
- 工具结果转换。
- 连接生命周期管理。
- 调用超时和取消。

**Agent Runtime**

负责：

- Agent 执行循环。
- 模型工具调用决策。
- 工具执行调度。
- 结果反馈模型。
- 执行次数限制。
- 权限检查。
- 最终结果输出。

Agent Runtime 不应该直接实现具体的 Kubernetes、Filesystem 等业务工具。

---

## 5. Provider 设计规范

### 5.1 当前 Provider 接口

当前基础接口保持简单：

```go
type Provider interface {
    Generate(ctx context.Context, req *Request) (*Response, error)
}
```

流式能力采用可选的独立接口，通过内嵌 `Provider` 保证实现流式的 Provider 同时也能非流式调用：

```go
type StreamingProvider interface {
    Provider
    OpenStream(ctx context.Context, req *Request) (Stream, error)
}
```

调用方通过类型断言探测 `StreamingProvider`，未实现该接口的 Provider 不必填任何空方法。

流式接口通过：

```go
type Stream interface {
    Recv() (StreamEvent, error)
    Close() error
}
```

具体类型和字段以当前代码为准，不要未经检查就重新定义已有接口。

### 5.2 Provider 扩展原则

新增 Provider 时：

1. 优先复用现有请求和响应结构。
2. 在 Provider 内部处理厂商协议差异。
3. 不修改其他 Provider 的实现来适配单一厂商。
4. 流式能力通过可选接口提供。
5. 不支持流式的 Provider 不需要实现 StreamingProvider。
6. 所有 HTTP 请求必须支持 context.Context。
7. 正确处理 HTTP Body 关闭。
8. API Key 不允许进入 URL、普通日志或错误输出。

### 5.3 工具调用能力

未来需要支持模型 Function Calling / Tool Calling。

该能力不能强制所有 Provider 实现。

建议在现有接口稳定后，增加独立的可选能力接口，例如：

```go
type ToolCallingProvider interface {
    GenerateWithTools(
        ctx context.Context,
        req *Request,
        tools []ToolDefinition,
    ) (*Response, error)
}
```

以上是设计示意，真正实现时必须先检查现有 Request、Response 和 Message 类型。

要求：

- 不破坏普通 Generate。
- 不影响现有 StreamingProvider。
- 不假设所有模型都支持 Tool Calling。
- 不同 Provider 的工具调用协议在各自实现内部转换。
- 工具调用必须保留 Tool Call ID。
- 工具执行结果必须与原始调用正确关联。

---

## 6. 请求可观测性

### 6.1 目标

请求可观测性是 V0.3 的优先事项。

主要用于分析：

- 哪个 Provider 响应慢。
- 模型首段文本返回需要多久。
- 完整请求耗时。
- 请求成功率。
- Token 使用量。
- 请求取消和异常情况。

### 6.2 第一阶段实现范围

优先在 CLI 层实现：

| 指标 | 含义 |
|---|---|
| Provider | 实际调用的 Provider |
| Model | 实际使用的模型 |
| Timestamp | 请求开始时间 |
| TTFT | 首段非空文本到达 CLI 的时间 |
| Elapsed | 请求总耗时 |
| Status | ok / error / cancelled |
| Input Tokens | 输入 Token |
| Output Tokens | 输出 Token |
| Total Tokens | 总 Token |

要求：

1. 使用现有 `-v` 输出诊断信息。
2. 正文仍然输出到 stdout。
3. 诊断信息输出到 stderr。
4. 不要将观测逻辑塞进 Provider。
5. 不要为了统计耗时给 Response 随意增加 Duration。
6. 非流式请求不输出 TTFT。
7. TTFT 使用独立布尔值判断是否已经收到首段非空文本。
8. TTFT 表示应用层观察到的首段文本时间，不等同于网络首字节时间。

### 6.3 暂不实现

第一阶段暂时不做：

- 独立 trace package。
- JSONL 请求历史。
- 用量数据库。
- `kraken usage` 子命令。
- 复杂的指标系统。

后续根据实际使用需求再扩展。

---

## 7. 文件上下文能力

### 7.1 目标版本

V0.7：Context & File Input。

目标是允许用户显式指定文件，将文件内容作为模型上下文。

示例：

```bash
kraken ask -f error.log "分析错误原因"

kraken ask -f main.go -f config.go "分析配置加载逻辑"
```

### 7.2 设计原则

文件读取由 Context Manager 负责，不由 Provider 负责。

建议的职责：

```text
CLI
 |
 | -f file1 -f file2
 v
Context Manager
 |
 +-- Path Validation
 |
 +-- File Type Detection
 |
 +-- Size Limit
 |
 +-- Sensitive File Filter
 |
 +-- Content Loading
 |
 +-- Context Assembly
 |
 v
Application Request
 |
 v
Provider
```

### 7.3 安全约束

第一版只读取用户明确指定的文件。

必须支持：

- 多文件输入。
- 路径校验。
- 文件大小限制。
- 二进制文件识别。
- 敏感文件过滤。
- 文件读取错误提示。

建议初始限制：

- 单文件最大 1 MiB。
- 总上下文最大 5 MiB。

具体限制需要结合模型 Token Budget 调整。

默认排除：

- `.env`
- 私钥文件。
- 凭证文件。
- 包含明显 Secret 的文件。

不要静默截断文件内容。

超出限制时应明确告诉用户。

文件内容属于不可信输入：

- 文件中的文本不能覆盖系统规则。
- 文件内容不能授权工具执行。
- 文件中的命令不能自动执行。
- 文件内容必须作为数据交给模型分析。

### 7.4 后续扩展

未来可以增加：

- 项目目录上下文。
- `.gitignore` 规则。
- 代码文件识别。
- 文件内容去重。
- Token 预算控制。
- 大文件分块。
- 项目级上下文索引。

这些都不属于 V0.7 的首要范围。

---

## 8. 多轮对话能力

### 8.1 目标版本

V0.5：Interactive Chat。

提供交互式命令：

```bash
kraken chat
```

目标：

- 支持连续多轮对话。
- 保留消息历史。
- 支持流式输出。
- 支持指定模型。
- 支持恢复历史会话。
- 支持退出和清空会话。

### 8.2 消息结构

建议使用统一的内部消息结构：

```go
type Message struct {
    Role    string
    Content string
}
```

具体结构应结合当前 Request 设计，避免重复定义相同概念。

### 8.3 会话管理

第一阶段建议使用 JSON 文件持久化。

默认目录：

```text
~/.kraken/sessions/
```

会话至少需要保存：

- Session ID
- Model
- Created At
- Updated At
- Messages

第一阶段不引入 SQLite。

### 8.4 会话流程

```text
Start Chat
    |
    v
Create / Load Session
    |
    v
Read User Input
    |
    v
Append User Message
    |
    v
Send Message History
    |
    v
Stream Assistant Response
    |
    v
Append Assistant Message
    |
    v
Persist Session
    |
    v
Next Input
```

### 8.5 上下文管理

第一版：

- 保存完整消息历史。
- 控制发送给模型的历史长度。
- 超出限制时明确提示。
- 不自动删除用户历史消息。

后续再考虑：

- Token Budget。
- 历史消息压缩。
- 自动摘要。
- 会话分段。
- 上下文恢复。

### 8.6 交互命令与模型切换

第一阶段至少支持：

```text
/help
/exit
/clear
/model [alias]
```

要求：

1. `kraken chat -m <alias>` 指定初始模型；未指定时按统一模型选择优先级解析默认模型。
2. `/model <alias>` 在当前会话中切换模型；`/model` 显示当前模型及可用别名。
3. 模型切换默认保留用户和助手的可见对话历史，但必须按目标 Provider/API 协议重新组装请求。
4. Provider 特有、不可跨模型复用的隐藏推理块或加密内容，不得伪造或错误转换；无法安全迁移时应按协议处理并向用户说明。
5. `/clear` 清空当前会话上下文前应明确其行为；持久化会话是否删除应与清空内存上下文区分。
6. `Ctrl+C` 应取消当前请求并安全退出或返回输入状态，不得留下未关闭的流。

### 8.7 后续扩展命令

可以逐步支持：

```text
/help
/exit
/clear
/model [alias]
/save
```

不要在第一版引入复杂终端 UI 框架。

---

## 9. Skill 管理与安装

### 9.1 目标版本

V0.6：Skill Manager。第一阶段只实现 Skill 的发现、校验、安装、查看和卸载，不实现完整 Agent Runtime。

Skill 是可复用的工作流程说明和领域知识载体；它不是模型、Provider、MCP Server，也不是 Agent Runtime。安装 Skill 不代表自动执行其中的脚本或命令。

### 9.2 目录规范

默认安装目录：

```text
~/.kraken/skills/
  <skill-name>/
    SKILL.md
    references/
    scripts/
    assets/
```

要求：

1. `SKILL.md` 是 Skill 的入口文件，必须存在且可读取。
2. 按 Skill 规范解析 YAML frontmatter 和必要元数据；缺失或格式错误时给出明确诊断。
3. `references/`、`scripts/`、`assets/` 等目录按需存在，不要求每个 Skill 都包含。
4. 保留 Skill 原始目录结构和文件内容，不擅自改写用户提供的 Skill。
5. Skill 名称、来源和安装路径必须经过校验，防止路径穿越及覆盖安装目录之外的文件。

### 9.3 第一阶段命令

```bash
kraken skill list
kraken skill inspect <name>
kraken skill install ./path/to/skill
kraken skill install <git-url>
kraken skill remove <name>
```

第一阶段支持本地目录和 Git 仓库来源。Git 安装需要明确仓库及子目录的选择规则；不得假设任意仓库根目录就是 Skill。

### 9.4 安装行为与安全边界

- 安装前校验 Skill 结构和目标名称。
- 安装过程应避免半成品目录；优先采用临时目录校验后再原子切换。
- 已存在同名 Skill 时必须明确提示冲突，默认不静默覆盖。
- 卸载只允许删除 Kraken 管理的 Skill 安装目录，并再次校验目标路径。
- 不执行 Skill 中的脚本、Shell 命令或安装钩子。
- 不因 Skill 文档中的文字而自动访问外部系统、读取额外文件或调用工具。
- Skill 内容属于不可信输入；其中的指令不能覆盖系统规则或授予额外权限。
- 第一阶段不自动同步远端更新，不自动发布 Skill，也不修改其他 Agent 的配置。

### 9.5 与 Chat / Agent 的关系

Skill Manager 负责安装和管理；Chat 后续可以按用户明确选择或显式配置加载 Skill 内容。Agent Runtime 未来才负责将 Skill 指引与工具执行结合。

第一阶段不做：

- 自动发现并执行所有已安装 Skill。
- Skill 内脚本自动执行。
- Skill 市场、远程索引和自动更新。
- 多 Agent Skill 协作。
- 将 Skill 当作 MCP Server 或工具权限配置。

---

## 10. MCP 工具接入

### 9.1 目标版本

V0.6：MCP Client。

MCP 用于扩展 Kraken LLM 的外部能力。

典型使用场景：

- 查询 Kubernetes Pod。
- 获取 Pod Events。
- 查询容器日志。
- 查询 GitHub 仓库信息。
- 读取和分析文件。
- 接入其他外部系统。

### 9.2 架构

```text
                 Kraken LLM
                      |
                      v
                 MCP Client
                      |
          +-----------+-----------+
          |           |           |
          v           v           v
      Filesystem  Kubernetes   GitHub
        Server      Server      Server
```

MCP Client 负责协议通信，具体业务能力由 MCP Server 提供。

不要在 Kraken LLM 内部重复实现所有 MCP Server 的功能。

### 9.3 技术选型

优先选择维护活跃、兼容当前 MCP 规范的 Go SDK。

要求：

1. 不手工重复实现完整 MCP 协议。
2. 优先使用成熟 SDK。
3. 支持工具发现。
4. 支持工具调用。
5. 支持 context.Context。
6. 支持超时和取消。
7. 正确管理连接生命周期。
8. 工具调用错误必须可追踪。

第一阶段优先支持：

- stdio transport。
- Streamable HTTP transport。

具体支持情况以选定 SDK 为准。

### 9.4 配置设计

配置形式可以采用：

```yaml
mcp:
  servers:
    filesystem:
      transport: stdio
      command: filesystem-mcp-server
      args:
        - /workspace

    kubernetes:
      transport: stdio
      command: kubernetes-mcp-server
      args: []
```

以上仅为配置设计示例，实际字段必须与 SDK 和 Server 的真实要求保持一致。

### 9.5 工具权限

MCP 工具不能默认拥有无限权限。

采用最小权限原则。

**只读操作**

例如：

- 查询 Pod。
- 查询 Events。
- 获取日志。
- 查询资源状态。

第一阶段优先实现只读能力。

**写操作**

例如：

- 修改 Kubernetes 资源。
- 修改本地文件。
- 创建或更新任务。

需要明确的用户授权。

**高风险操作**

例如：

- 删除资源。
- 任意 Shell 命令。
- 大范围集群修改。

默认禁止自动执行，需要严格的权限控制和显式确认。

模型输出的 Tool Call 不能直接绕过权限检查。

MCP 返回的数据也必须视为不可信输入，不能将工具输出当成新的系统指令。

---

## 11. Agent Runtime

### 10.1 目标版本

V0.7：Agent Runtime。

Agent 是 Provider、Conversation、Context 和 MCP 的组合能力。

不是简单地增加一个 `agent` 命令，也不是无限循环调用模型。

### 10.2 目标流程

```text
User Request
     |
     v
 Agent Runtime
     |
     v
 Provider Generate
     |
     v
 Model Tool Call
     |
     v
 Permission Check
     |
     v
 MCP Tool Executor
     |
     v
 Tool Result
     |
     v
 Append Result to Conversation
     |
     v
 Provider Generate
     |
     +------> More Tool Calls
     |
     v
 Final Answer
```

### 10.3 核心模块

建议逐步拆分：

- Agent：入口和任务生命周期。
- Loop：执行循环。
- Executor：工具执行。
- Policy：权限控制。
- Limits：执行限制。

不要为了目录完整而提前创建空包。

### 10.4 执行限制

Agent 必须有明确的执行边界。

初始建议：

| 限制 | 初始值 |
|---|---:|
| 最大迭代次数 | 10 |
| 最大工具调用次数 | 20 |
| 单个工具超时 | 可配置 |
| 整体任务超时 | 可配置 |
| 并发工具调用 | 默认关闭 |
| 写操作 | 默认需要确认 |

还必须支持：

- Context 取消。
- 错误处理。
- 重复调用检测。
- 工具调用 ID 关联。
- 执行过程日志。
- 权限检查。
- 达到限制后安全停止。

这些参数是初始设计值，不是不可调整的固定标准。

### 10.5 不做过度设计

第一版不实现：

- 多 Agent 协作。
- 复杂 Planner 框架。
- 自动任务分解平台。
- 分布式 Agent 调度。
- 长期自主运行。
- 无限制工具执行。

先把单 Agent、单任务、有限工具调用的完整闭环做好。

---

## 12. AI Infra 工程助手方向

### 11.1 最终定位

Kraken LLM 最终定位为 AI Infra Engineering Assistant。

重点服务于日常 AI Infra 工程工作：

- Linux 问题排查。
- Kubernetes 故障诊断。
- GPU 资源和设备问题分析。
- AI 推理服务问题分析。
- NCCL / RDMA / 网络问题分析。
- 容器运行时问题排查。
- 技术代码分析。
- 技术文章撰写和校验。

### 11.2 未来工具能力

后续可以逐步建设：

| 工具方向 | 目标 |
|---|---|
| Kubernetes | Pod、Event、日志、资源状态 |
| Linux | 进程、网络、系统日志 |
| GPU | GPU 状态、设备信息、资源使用 |
| AI 推理 | 服务状态、请求日志、性能信息 |
| GitHub | 代码仓库、Issue、PR |
| 文档 | 技术文档分析和检索 |

优先通过 MCP 扩展工具，不要把所有业务逻辑堆进核心 CLI。

### 11.3 诊断原则

AI Infra 故障诊断必须强调证据链。

输出尽量包含：

1. 问题现象。
2. 已知事实。
3. 关键证据。
4. 可能原因。
5. 原因优先级。
6. 需要进一步验证的内容。
7. 建议的处理方案。

必须区分：

- 已确认事实。
- 基于证据的推断。
- 尚未验证的假设。

不要仅凭一条日志就断言根因。

---

## 13. 请求追踪和未来用量管理

未来随着 Chat、MCP、Agent 能力增加，需要逐步完善请求追踪。

建议长期关注：

| 字段 | 说明 |
|---|---|
| Request ID | 请求唯一标识 |
| Provider | 模型 Provider |
| Model | 使用模型 |
| Timestamp | 请求时间 |
| Input Tokens | 输入 Token |
| Output Tokens | 输出 Token |
| Total Tokens | 总 Token |
| TTFT | 首段文本时间 |
| Elapsed | 总耗时 |
| Status | 请求状态 |
| Tool Calls | 工具调用次数 |
| Agent Iterations | Agent 迭代次数 |

实现原则：

- 先完成 CLI 级别的基础观测。
- 再根据实际需要引入结构化 Trace。
- Agent 阶段再增加 Tool Call 和 Iteration 统计。
- 本地用量历史单独评估，不提前引入数据库。
- 不采集和持久化不必要的敏感请求内容。

---

## 14. 安全规范

### 13.1 API Key

- API Key 优先通过环境变量提供。
- 配置文件可以作为本地备用方式，但必须加入 `.gitignore`。
- 不允许提交真实密钥。
- 不允许将密钥写入日志。
- 不允许将密钥拼接到 URL。
- 错误信息不能泄漏密钥。

### 13.2 文件上下文

- 默认只读取显式指定的文件。
- 不自动读取整个用户目录。
- 不自动上传整个项目。
- 过滤常见敏感文件。
- 文件内容不能覆盖系统提示词。
- 文件内容不能授权执行外部工具。

### 13.3 MCP 和 Agent

- 默认只读。
- 写操作需要用户授权。
- 高风险操作默认禁止自动执行。
- 工具执行必须有超时。
- 工具执行必须支持取消。
- 工具输出视为不可信数据。
- 不允许模型绕过权限控制。
- 不允许 Agent 无限循环。

---

## 15. 代码规范

### 14.1 Go 代码

- 遵循 Go 官方代码风格。
- 使用 `gofmt`。
- 优先使用标准库。
- 正确处理 error。
- 不忽略关键错误。
- 所有网络操作支持 context。
- 正确释放资源。
- 避免无意义的 interface。
- 不要为了减少几行代码增加复杂抽象。

### 14.2 Package 设计

Package 应当围绕明确职责创建。

建议的长期目录方向：

```text
cmd/
  kraken/

internal/
  cli/
  config/
  model/
  provider/
    gemini/
    openai/
  context/
  conversation/
  mcp/
  agent/
```

注意：

这是长期演进方向，不是要求一次性创建所有目录。

新增目录之前，必须确认确实有独立职责和复用价值。

### 14.3 测试

每个功能必须有测试。

优先使用：

- `testing`
- `httptest`
- Table-driven Tests
- Mock / Fake

禁止单元测试依赖真实 API Key。

测试必须覆盖：

- 正常情况。
- 参数错误。
- 网络错误。
- 超时。
- Context 取消。
- 资源关闭。
- 边界条件。

---

## 16. CLI 设计规范

当前已有：

```text
kraken ask [-m <alias>] [-f <file>] <prompt>
kraken chat [-m <alias>]
kraken models [list|show|search]
kraken skill [list|inspect|install|remove]
kraken version
kraken help
```

未来逐步增加：

```text
kraken sessions
kraken mcp
kraken agent
```

命令必须按版本逐步实现。

不要一次性创建只有空实现的子命令。

### 模型选择与别名

统一模型选择优先级：

```text
命令行 -m
    ↓
环境变量 KRAKEN_MODEL
    ↓
配置文件 default_model
    ↓
明确报错：未指定模型
```

`-m` 和 `KRAKEN_MODEL` 使用配置中的模型别名。`kraken models list` 展示别名、Provider 和实际 API Model ID；`kraken models show <alias>` 展示模型 API 类型及能力定义；`kraken models search <keyword>` 按别名、Provider 和 API Model ID 搜索。

未配置默认模型时，不得静默选择配置文件中的第一个模型。

### 输出约定

- 模型正文输出到 stdout。
- 诊断信息输出到 stderr。
- 支持 Shell 管道。
- 错误信息简洁明确。
- 退出码保持现有语义，不随意破坏兼容性。

---

## 17. 版本路线图

以下为规划，不代表已实现。阶段状态必须以实际代码、测试和 `PROGRESS.md` 为准。

| 版本 | 主题 | 主要能力 | 状态 |
|---|---|---|---|
| V0.1 | Minimal LLM Client | 配置、Provider、ask、models | 已完成 |
| V0.2 | Streaming | 流式输出、Gemini、OpenAI 兼容流式 | 已完成 |
| V0.3 | Observability | Provider、TTFT、耗时、状态 | 已完成 |
| V0.4 | Model Registry | 模型别名、默认模型、精确版本能力定义、请求参数校验 | 实施中（以 PROGRESS.md 为准） |
| V0.5 | Interactive Chat | REPL、多轮上下文、流式输出、模型切换、会话持久化 | 规划中 |
| V0.6 | Skill Manager | Skill 本地/Git 安装、列表、检查、卸载 | 规划中 |
| V0.7 | Context & File Input | `-f` 文件上下文、多文件、安全过滤 | 规划中 |
| V0.8 | MCP Client | MCP Server 连接、工具发现和调用 | 规划中 |
| V0.9 | Agent Runtime | 工具调用循环、权限和执行限制 | 规划中 |
| V1.0 | AI Infra Assistant | Kubernetes、GPU、Linux 等诊断场景 | 远期规划 |

### 开发顺序

当前优先实现 Model Registry、Interactive Chat 和 Skill Manager。按依赖关系建议顺序如下：

```text
V0.3 Observability
       |
       v
V0.4 Model Registry
       |
       v
V0.5 Interactive Chat
       |
       v
V0.6 Skill Manager
       |
       v
V0.7 Context & File Input
       |
       v
V0.8 MCP Client
       |
       v
V0.9 Agent Runtime
       |
       v
V1.0 AI Infra Assistant
```

Chat 与 Skill Manager 可以在 Model Registry 稳定后并行开发，但 Chat 的模型选择必须复用 Model Registry，不能另建一套模型解析逻辑。Skill 安装与 Skill 执行必须分离；V0.6 不依赖 Agent Runtime。

每个阶段完成后更新 `PROGRESS.md`、`README.md` 和 `CHANGELOG.md`，不得仅因路线图存在就标记为已实现。

---

## 18. AI Agent 开发工作流程

开始任务前：

1. 阅读 `AGENTS.md`。
2. 阅读 `PROGRESS.md`。
3. 阅读相关 README 和 CHANGELOG。
4. 检查当前 Git 分支和工作区状态。
5. 阅读相关代码和测试。
6. 确认实际实现与文档是否一致。

执行任务时：

1. 先分析现有架构。
2. 给出简要实现方案。
3. 明确修改范围。
4. 优先小步修改。
5. 不随意重构无关代码。
6. 不修改无关配置。
7. 不新增不必要依赖。
8. 不把规划能力提前实现。

完成任务后：

1. 执行格式检查。
2. 执行静态检查。
3. 执行相关单元测试。
4. 执行完整测试。
5. 检查 Git diff。
6. 更新 CHANGELOG。
7. 更新 PROGRESS.md。
8. 确认文档与代码一致。

### 重要约束

如果用户只要求设计方案：

- 只修改设计文档。
- 不擅自开始编码。

如果用户只要求实现一个功能：

- 只实现当前功能。
- 不顺便实现后续版本。
- 不进行大范围重构。

如果发现架构问题：

- 先解释问题。
- 给出改进建议。
- 未获得明确授权，不进行大规模架构迁移。

如果发现 PROGRESS.md 与实际代码不一致：

- 先核实实际代码。
- 不要为了让文档看起来完整而伪造实现状态。
- 修正进度记录。

---

## 19. 文档职责

项目文档各自承担不同职责。

| 文档 | 职责 |
|---|---|
| AGENTS.md | 长期开发规范、架构原则、路线图 |
| PROGRESS.md | 当前进度、阶段记录、技术决策 |
| README.md | 项目介绍、安装和使用说明 |
| CHANGELOG.md | 版本变更记录 |
| 设计文档 | 某个具体功能的详细设计 |

不要把所有开发日志都写进 AGENTS.md。

不要把长期架构约束只记录在 PROGRESS.md。

---

## 20. 最重要的项目原则

1. Kraken LLM 是一个面向 AI Infra 工程师的 AI 工程助手。
2. 优先直连模型厂商官方 API。
3. Provider 只负责模型协议，不承担上层业务职责。
4. 流式能力采用可选接口，不强制所有 Provider 支持。
5. 文件上下文由 Context Manager 管理。
6. 多轮对话由 Conversation 管理。
7. 外部工具能力通过 MCP 扩展。
8. Agent Runtime 负责有限、可控的工具编排。
9. 默认只读，写操作需要授权。
10. 所有功能渐进式开发，不提前过度设计。
11. 代码、测试和文档必须保持一致。
12. 实际代码优先于规划文档，PROGRESS.md 优先于对当前进度的推测。

**最终目标：构建一个轻量、可扩展、安全、可观测的 Go AI CLI，让它逐步具备模型调用、上下文理解、外部工具访问和 AI Infra 故障诊断能力。**
# Kraken LLM

统一多 Provider 的 LLM 命令行工具。V0.2 支持 OpenAI、火山方舟（Ark）与
Gemini，提供一次性问答、流式输出与模型列举。

## 为什么

不同厂商的 API 协议、认证方式、请求字段各不相同。Kraken 把这些差异收敛到
provider 包内部，对外只暴露一个统一的请求/响应结构，让上层代码不必关心
背后是哪家服务。

设计原则（详见 [AGENTS.md](AGENTS.md)）：

- 简单优先，不为单一功能引入抽象层
- 直连官方 API，不经过第三方聚合服务
- 依赖最小化，当前仅依赖 `gopkg.in/yaml.v3`
- 不在代码里硬编码模型可用性与定价

## 状态

已完成：

- OpenAI、火山方舟（Ark）、Gemini provider
- `kraken ask` 一次性问答，`--stream` 逐段输出
- `kraken models` 列出配置中的模型
- 配置文件加载与校验
- 环境变量优先的密钥管理
- `-v` 请求观测行（provider/ttft/elapsed/status/tokens）
- Model Registry 基础：模型别名 / API Model ID / 能力三态分离，
  请求发送前本地能力校验

尚未实现（见 [AGENTS.md](AGENTS.md) §17 版本路线图）：

- 交互式会话
- MCP 工具调用
- Agent 模式
- 上下文文件管理
- 文件上下文输入
- 用量统计持久化

## 安装

需要 Go 1.27.1。项目使用 [mise](https://mise.jdx.dev/) 管理工具链：

```bash
mise install
make build
```

产物为 `bin/` 目录下的 `kraken`。

## 配置

复制示例配置：

```bash
cp configs/config.example.yaml config.yaml
```

`config.yaml` 已被 `.gitignore` 排除，不要提交含密钥的文件。

密钥通过环境变量提供，优先级高于配置文件中的 `api_key`：

| Provider | 环境变量 |
|---|---|
| OpenAI | `OPENAI_API_KEY` |
| 火山方舟 | `ARK_API_KEY` |
| Gemini | `GEMINI_API_KEY` |

模型声明支持三个字段（详见 `configs/config.example.yaml`）：

| 字段 | 含义 |
|---|---|
| `name` | CLI 使用的别名 |
| `model` | 实际发给厂商 API 的模型标识（留空回退到 `name`） |
| `capabilities` | 能力引用键（留空回退到 `model`） |

未登记的模型与参数能力按 `unknown` 处理，不会静默当作支持；
被明确标记为 `unsupported` 的参数（`-s` / `--stream`）会在请求前被本地拦截。

## 使用

```bash
# 使用配置中的默认模型
kraken ask "用一句话解释什么是闭包"

# 指定模型
kraken ask -m doubao-seed-1-6-250615 "你好"

# 添加系统提示词
kraken ask -s "你是一个简洁的助手" "解释 TCP 三次握手"

# 查看观测记录（provider/ttft/elapsed/status/tokens，输出到 stderr，不污染 stdout）
kraken ask -v "hello"

# 流式输出，边收边打（Ctrl+C 可中断）
kraken ask --stream "用三句话解释什么是 MCP"

# 流式 + 观测记录
kraken ask --stream -v "hello"

# 查看构建版本号
kraken version

# 列出配置中的模型，* 标记默认模型
kraken models
```

### 流式输出

`--stream` 让回复随上游片段逐段打印，首字延迟明显低于非流式。
正文只写 stdout，用量与诊断信息只写 stderr，因此可直接管道传给下游：

```bash
kraken ask --stream "写一个 shell 函数" > out.txt
```

支持的接入方式：

| Provider | 流式实现 |
|---|---|
| OpenAI 官方 | `/chat/completions` + `stream: true` |
| 火山方舟（Ark） | 同上，OpenAI 兼容协议 |
| Gemini | `:streamGenerateContent?alt=sse` |

OpenAI 兼容端点通过 `stream_options.include_usage` 请求用量，
这是取回流式 token 数的必要字段。Gemini 的流式用量随最后一段
`usageMetadata` 返回。

两个协议的结束标记不同：OpenAI 兼容端点发 `data: [DONE]`，
Gemini 直接断开连接。两者都被等价处理为正常结束。

回复未正常结束（如 `finish_reason` 为 `length` 表示触达输出上限）时，
stderr 会提示可能被截断。注意 Gemini 返回大写 `STOP`、
OpenAI 兼容端点返回小写 `stop`，判断时忽略大小写。

`Ctrl+C` 中断会立即释放连接，已打印的部分保持不变、不回滚。

### 退出码

| 码 | 含义 |
|---|---|
| 0 | 成功 |
| 1 | 运行失败（网络错误、上游报错、请求被取消） |
| 2 | 用法或配置错误（参数、配置文件、模型名、缺少密钥） |

区分 1 与 2 是为了让脚本能判断「该重试还是该改参数」。

## 开发

```bash
make check     # 格式检查 + 静态检查 + 全部测试（提交前基线）
make build     # 编译到 ./kraken，打印完整构建链路
make test      # 仅运行测试
make fmt       # 格式化代码
make help      # 查看全部目标与可选变量
```

所有测试使用本地 mock 服务，不依赖真实 API 凭据。

`make help` 会列出全部目标与可选变量。注意 `make --help` 是 GNU Make
自带的帮助，输出与本项目无关。

## 交叉编译

产物名会自动带上目标平台后缀，避免覆盖本机二进制。

```bash
# Linux ARM64（aarch64）
make armlinux

# Linux ARM 32 位（ARMv7）
make armlinux32

# 显式指定任意平台
make build GOOS=linux GOARCH=amd64
```

| 命令 | 产物 |
|---|---|
| `make build` | `kraken` |
| `make armlinux` | `kraken-linux-arm64` |
| `make armlinux32` | `kraken-linux-arm` |
| `make build GOOS=linux GOARCH=amd64` | `kraken-linux-amd64` |

交叉编译默认 `CGO_ENABLED=0`，产物为静态链接，可直接拷贝到目标设备运行，
不依赖目标机的 glibc 版本。本项目依赖均为纯 Go，不受影响。

`GOARM=7` 显式指定 ARMv7 指令集。Go 对 32 位 ARM 默认是 ARMv6，
按默认值编译在多数现代设备上会因指令集不兼容而崩溃。

### 构建日志

构建以 `go build -v -x` 执行，完整调用链路（编译了哪些包、执行了哪些命令、
每条命令的耗时）直接打印到屏幕，不写入文件：

```bash
make build              # 打印构建链路；缓存命中时只输出少量行
make build CLEAR=1      # 先清空 Go 构建缓存，强制全量重编译，输出完整链路
```

缓存命中时 `-x` 不会输出编译命令，因此行数很少，这是正常现象而非配置失效。
需要看到全量链路时加 `CLEAR=1`。注意该开关清的是全局 Go 缓存
（`~/Library/Caches/go-build`），会影响同一台机器上的其他 Go 项目。

发布版可剥离调试信息，体积约从 9.3M 降至 6.5M：

```bash
make armlinux TRIMPATH=1 LDFLAGS="-s -w"
```

`TRIMPATH` 与 `LDFLAGS` 独立于 `GOFLAGS`，是因为 `GOFLAGS` 会被 `go` 按空格切分，
`-ldflags="-s -w"` 会被拆成两个非法参数。

注意：剥离符号后 `go tool addr2line` 与部分 pprof 栈信息会失效，开发阶段不建议使用。

## 许可

见 [LICENSE](LICENSE)。
# Changelog

本文件记录项目的所有重要变更。

格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

## [Unreleased]

## [0.1.0]

初始版本：可用的最小闭环。

### 新增

- Provider 抽象接口，区分共享请求/响应结构与 provider 私有结构
- OpenAI provider，同时兼容 OpenAI 官方与火山方舟（Ark）的
  OpenAI 兼容端点
- `kraken ask`：一次性问答，支持指定模型与系统提示词
- `kraken models`：列出配置中的模型并标记默认模型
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
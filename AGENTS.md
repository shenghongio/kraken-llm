# AGENTS.md

# Kraken LLM — AI Engineering Assistant

## 1. Project Overview

Kraken LLM is a lightweight, extensible AI engineering assistant written in Go.

It provides a unified CLI for interacting with multiple LLM providers through their official APIs and supports MCP (Model Context Protocol) for external tools and data sources.

The project aims to provide a practical AI assistant for software development, technical writing, project analysis, and infrastructure troubleshooting.

Primary use cases:

- Multi-provider LLM invocation.
- Technical discussions and knowledge exploration.
- Go code generation and development.
- Code explanation and code review.
- Technical article writing and proofreading.
- Project source code analysis.
- Linux troubleshooting.
- Kubernetes troubleshooting.
- GPU and AI infrastructure troubleshooting.
- MCP-based external tool integration.
- Agent-based engineering workflows.

Kraken LLM is a personal AI engineering assistant, not an LLM gateway or model hosting platform.

## 2. Core Design Principles

### 2.1 Simplicity First

- Keep the implementation lightweight.
- Prefer straightforward Go implementations.
- Avoid unnecessary abstractions and design patterns.
- Avoid over-engineering.
- Prefer the Go standard library whenever practical.
- Keep third-party dependencies minimal.
- Introduce dependencies only when they provide clear value.

### 2.2 Direct Provider API Access

Kraken LLM communicates directly with officially supported provider APIs.

Supported integration methods:

- Official provider APIs.
- Official provider SDKs.
- Documented and explicitly authorized provider API endpoints.
- Officially supported OpenAI-compatible APIs.

Do not introduce unauthorized third-party model aggregation or proxy services.

Do not depend on:

- OpenRouter.
- LiteLLM as an external model gateway.
- Undocumented internal IDE APIs.
- Reverse-engineered authentication.
- Browser Cookie reuse.
- Subscription credential sharing.
- Simulated web application login.

Do not use personal subscription credentials or IDE OAuth credentials as a substitute for official API authorization.

### 2.3 Provider Independence

The application must not be tightly coupled to any particular model provider.

Users should be able to switch models without changing application code.

Provider-specific implementations must remain isolated.

Business logic should depend on small, stable interfaces.

### 2.4 Token Efficiency

Reducing unnecessary model consumption is a primary design objective.

Prioritize:

- Avoiding unnecessary context transmission.
- Reusing conversation context appropriately.
- Configurable context limits.
- Model selection based on task complexity.
- Token usage tracking.
- Avoiding repeated file reads and redundant requests.
- Controlling output length.
- Avoiding unnecessary Agent loops.

Do not sacrifice answer quality simply to minimize token usage.

## 3. Technology Stack

Primary language:

- Go.

Recommended components:

- Go standard library.
- net/http for HTTP communication.
- encoding/json for JSON handling.
- context for cancellation and timeouts.
- YAML library for configuration.
- Cobra for CLI management when useful.
- An established Go MCP SDK implementing the official MCP protocol.

Use official provider SDKs when they materially simplify integration.

Avoid unnecessary dependencies.

## 4. Project Structure

Keep the project modular but lightweight.

```text
kraken-llm/
├── cmd/
│   └── kraken/
│       └── main.go
├── internal/
│   ├── cli/
│   ├── config/
│   ├── provider/
│   │   ├── provider.go
│   │   ├── gemini/
│   │   ├── openai/
│   │   └── anthropic/
│   ├── model/
│   ├── session/
│   ├── context/
│   ├── prompt/
│   ├── workspace/
│   ├── usage/
│   ├── mcp/
│   │   ├── client.go
│   │   ├── manager.go
│   │   ├── discovery.go
│   │   ├── tools.go
│   │   └── transport/
│   └── agent/
│       ├── runtime.go
│       ├── loop.go
│       ├── executor.go
│       └── policy.go
├── prompts/
│   ├── coding/
│   ├── writing/
│   └── troubleshooting/
├── configs/
│   └── config.example.yaml
├── docs/
├── AGENTS.md
├── CHANGELOG.md
├── Makefile
├── go.mod
└── README.md
```

Package responsibilities:

- cmd/kraken: Application entry point.
- internal/cli: CLI commands and terminal interaction.
- internal/config: Configuration loading and validation.
- internal/provider: Provider interfaces and registration.
- internal/model: Model selection and model metadata.
- internal/session: Conversation history and persistence.
- internal/context: Context assembly and management.
- internal/prompt: System prompts and task templates.
- internal/workspace: Project and file access.
- internal/usage: Token and request usage statistics.
- internal/mcp: MCP Client lifecycle, connections, discovery and tool invocation.
- internal/agent: Agent execution loop, tool orchestration and policies.

Do not create additional packages without a concrete requirement.

## 5. Provider Architecture

Define a small provider abstraction.

The provider interface should support:

- Non-streaming generation.
- Streaming generation.
- Model identification.
- Usage information when available.
- Tool/function calling when supported.

Conceptual interface:

```go
type Provider interface {
    Generate(
        ctx context.Context,
        req *Request,
    ) (*Response, error)

    Stream(
        ctx context.Context,
        req *Request,
    ) (<-chan StreamEvent, error)
}
```

Requirements:

- Keep shared request and response structures minimal.
- Keep provider-specific structures inside provider packages.
- Do not force unsupported features into every provider.
- Use capability interfaces for optional features when necessary.
- Support provider-specific authentication.
- Support provider-specific API endpoints.
- Support configurable request timeouts.
- Normalize tool calls into a shared internal representation.
- Preserve provider-specific metadata when required.

Do not build a complicated plugin framework.

## 6. Model Management

Model selection must be independent of provider implementation.

Users should be able to:

- List configured models.
- Select models by name.
- Change the default model.
- Switch models per request.
- Associate models with providers.
- Configure model-specific parameters.
- Identify tool-calling and streaming capabilities.

Example:

```bash
kraken models

kraken -m gemini-2.5-flash

kraken -m gemini-2.5-flash-lite

kraken config set model gemini-2.5-flash
```

Model names must be configurable.

Do not hardcode model availability or pricing.

Do not assume every model supports the same capabilities or parameters.

## 7. Provider Integration

### 7.1 Gemini

Gemini is the initial provider.

Initial target models:

- gemini-2.5-flash
- gemini-2.5-flash-lite

Use Google's documented Gemini Developer API.

Requirements:

- Use API Key or another officially supported API authentication method.
- Keep API credentials separate from Google consumer account login.
- Do not reuse Gemini web application Cookies.
- Do not simulate Gemini web application login.
- Do not reuse Gemini Code Assist subscription credentials.
- Handle API quota and account restrictions.
- Handle model unavailability gracefully.

The application must not assume that Gemini Apps access and Gemini Developer API access share the same account status or service entitlement.

Model names and API configuration must remain configurable.

### 7.2 OpenAI

Support the official OpenAI API.

Support documented OpenAI-compatible APIs through configurable endpoints when explicitly authorized.

### 7.3 Anthropic

Support the official Anthropic API when implemented.

### 7.4 Other Providers

Additional providers may be integrated when they expose officially supported or explicitly authorized APIs.

Trae and similar services must only be integrated through official developer APIs or explicitly authorized interfaces.

Do not reverse-engineer private IDE endpoints or simulate undocumented subscription authentication.

## 8. MCP Architecture

MCP (Model Context Protocol) is the standard integration mechanism for external tools and data sources.

Kraken LLM acts as an MCP Client.

MCP Servers provide independent capabilities.

The application should support:

- MCP Server configuration.
- MCP Server connection management.
- Tool discovery.
- Tool invocation.
- Tool result handling.
- Connection lifecycle management.
- Error handling.
- Multiple MCP Servers.
- Server-specific permissions.

### 8.1 MCP Transport

Support the transports implemented by the selected MCP SDK and current protocol specification.

Prioritize:

- stdio.
- Streamable HTTP.

Do not introduce deprecated transport implementations unless required for compatibility.

### 8.2 MCP Tool Discovery

The MCP Client should discover tools dynamically.

Requirements:

- Retrieve available tools from connected servers.
- Parse tool names and descriptions.
- Parse input schemas.
- Validate tool arguments.
- Associate tools with their originating server.
- Handle server disconnections.
- Refresh tool metadata when necessary.

Do not hardcode individual MCP Server tools into the Agent Runtime.

### 8.3 MCP Tool Invocation

The MCP Client is responsible for invoking tools.

Requirements:

- Validate arguments against the discovered schema.
- Preserve the original server and tool identity.
- Handle invocation timeouts.
- Handle cancellation.
- Normalize tool results.
- Preserve structured content when available.
- Handle tool execution errors.
- Prevent duplicate tool execution caused by uncontrolled retries.

### 8.4 MCP Server Configuration

Example:

```yaml
mcp:
  servers:
    filesystem:
      enabled: true
      transport: stdio
      command: filesystem-server
      args:
        - /workspace

    kubernetes:
      enabled: true
      transport: streamable-http
      url: http://127.0.0.1:8080/mcp

    github:
      enabled: false
      transport: stdio
      command: github-mcp-server
```

This is an illustrative configuration. Actual fields must match the selected MCP SDK implementation.

Requirements:

- Validate configuration before connecting.
- Support enabling and disabling individual servers.
- Avoid exposing secrets in configuration output.
- Support environment-variable references for credentials.
- Keep server-specific configuration isolated.
- Do not automatically trust newly discovered tools.

## 9. Agent Runtime

Agent Runtime coordinates the LLM Provider, MCP Client, conversation context and execution policy.

Its responsibility is to implement the model-tool interaction loop.

Basic workflow:

1. Receive user input.
2. Assemble system instructions and conversation context.
3. Discover available tools.
4. Send the request to the selected model.
5. Inspect the model response.
6. If the response contains tool calls, validate them.
7. Check execution permissions.
8. Invoke the corresponding MCP tools.
9. Return tool results to the model.
10. Continue until the model produces a final response or execution limits are reached.

Requirements:

- Support multiple tool calls when the provider supports them.
- Support sequential tool execution.
- Support parallel execution only when safe and appropriate.
- Preserve conversation state.
- Limit the maximum number of Agent iterations.
- Limit tool execution duration.
- Support cancellation.
- Prevent infinite execution loops.
- Provide understandable execution traces.
- Distinguish model errors from tool errors.

Do not allow the model to directly execute arbitrary tools without policy validation.

### 9.1 Agent Execution Limits

Provide configurable limits:

- Maximum Agent iterations.
- Maximum tool calls per request.
- Maximum tool execution time.
- Maximum context size.
- Maximum output size.

Defaults should be conservative.

### 9.2 Tool Selection

The Agent Runtime should expose only relevant tools to the model when practical.

Do not send every available MCP tool to every request.

Tool descriptions should be clear and concise.

Avoid overwhelming the model with unnecessary tool metadata.

## 10. Tool Permission and Security Policy

Security is a core requirement.

Classify tools into permission levels:

### Read-only

Examples:

- List Kubernetes Pods.
- Get Kubernetes Events.
- Read container logs.
- Query Job status.
- Read source code.
- Query platform metadata.

These tools may be enabled by default when explicitly configured and trusted.

### Write Operations

Examples:

- Update Kubernetes resources.
- Modify files.
- Restart workloads.
- Create platform tasks.
- Change configurations.

Require explicit user confirmation.

### High-risk Operations

Examples:

- Delete resources.
- Execute arbitrary shell commands.
- Modify cluster-wide configurations.
- Change access permissions.
- Perform irreversible operations.

Require explicit confirmation and additional policy checks.

The Agent must never treat model-generated intent as authorization.

Additional requirements:

- Restrict MCP Server access to approved endpoints.
- Validate tool arguments.
- Protect credentials.
- Avoid logging secrets.
- Prevent unintended filesystem access.
- Handle untrusted tool output as data, not instructions.
- Do not automatically execute commands returned by the model.

## 11. CLI Design

The CLI should prioritize simplicity and usability.

### Interactive Chat

```bash
kraken

kraken chat

kraken chat -m gemini-2.5-flash
```

### One-shot Questions

```bash
kraken ask "Explain Kubernetes CRI"

kraken ask -m gemini-2.5-flash-lite \
    "Summarize this technical concept"
```

### File Analysis

```bash
kraken ask -f error.log \
    "Analyze the root cause of this error"

kraken ask -f docs/cri.md \
    "Review this article for technical accuracy"
```

### Project Analysis

```bash
kraken analyze ./kraken-ai-platform/

kraken analyze ./internal/provider/
```

### Agent Mode

```bash
kraken agent

kraken agent -m gemini-2.5-flash

kraken agent "Analyze this Kubernetes Job failure"
```

### MCP Management

```bash
kraken mcp list

kraken mcp status

kraken mcp tools

kraken mcp inspect filesystem
```

### Model Management

```bash
kraken models

kraken config show

kraken config set model gemini-2.5-flash
```

### Usage Statistics

```bash
kraken usage

kraken usage --today
```

Command names and flags should remain consistent.

Do not introduce redundant commands.

## 12. Interactive Conversation

Interactive conversation is a core feature.

Requirements:

- Multi-turn conversations.
- System instructions.
- Conversation history.
- Model switching during a session.
- Context cancellation.
- Ctrl+C handling.
- Clear conversation history.
- Session persistence.
- Streaming responses.
- Agent tool-call history.

Switching models should preserve conversation history when the message format is compatible.

Provider-specific conversation state must be handled explicitly when formats differ.

Do not silently discard conversation history.

## 13. Context Management

Context management is essential for quality and cost control.

Requirements:

- Maintain system instructions.
- Maintain conversation history.
- Support file and directory context.
- Support MCP tool metadata.
- Support tool results.
- Support configurable context limits.
- Avoid sending unnecessary content.
- Avoid reading unrelated project files.
- Support context truncation and summarization.
- Respect .gitignore and configurable exclusion rules.
- Avoid including sensitive files by default.

When analyzing a project:

1. Inspect the directory structure.
2. Identify relevant source files.
3. Exclude build artifacts and dependency directories.
4. Read only relevant files.
5. Assemble focused context.
6. Send the context to the selected provider.

Never blindly upload an entire repository.

## 14. Coding Assistant

Kraken LLM should support everyday software development.

Expected capabilities:

- Go code generation.
- Code explanation.
- Code review.
- Bug analysis.
- Refactoring suggestions.
- Architecture discussion.
- Unit test generation.
- Documentation generation.
- Project source code analysis.

Requirements:

- Respect existing project conventions.
- Understand surrounding code before suggesting changes.
- Prefer minimal and maintainable changes.
- Explain important implementation decisions.
- Do not invent unavailable APIs or dependencies.
- Distinguish verified facts from assumptions.

Future file modification capabilities must require explicit user authorization.

Never overwrite project files without approval.

## 15. Technical Writing Assistant

Technical article writing is a core use case.

Expected capabilities:

- Technical article drafting.
- Article restructuring.
- Technical proofreading.
- Terminology consistency checking.
- Grammar and typo correction.
- Technical accuracy review.
- Markdown formatting.
- Documentation generation.

Requirements:

- Preserve the author's original meaning and writing style.
- Do not fabricate technical facts.
- Identify uncertain technical claims.
- Distinguish language corrections from technical corrections.
- Preserve code blocks and command examples unless changes are necessary.
- Prefer clear, accurate and practical technical explanations.

Support custom writing prompts.

## 16. Troubleshooting Assistant

Kraken LLM should support infrastructure troubleshooting.

Initial technical domains:

### Linux

- Process analysis.
- System resource analysis.
- Kernel log interpretation.
- Network troubleshooting.
- Filesystem troubleshooting.

### Kubernetes

- Pod lifecycle analysis.
- Scheduling failures.
- Container runtime issues.
- CNI troubleshooting.
- Kubernetes Events analysis.
- Resource and node troubleshooting.

### GPU and AI Infrastructure

- NVIDIA device analysis.
- GPU resource allocation.
- NCCL troubleshooting.
- CUDA environment analysis.
- Distributed training failures.
- GPU container runtime issues.

Requirements:

- Analyze supplied logs and configuration.
- Use MCP tools to collect additional evidence when authorized.
- Identify relevant evidence.
- Separate facts from hypotheses.
- Explain possible root causes.
- Provide prioritized investigation steps.
- Avoid presenting speculation as confirmed conclusions.

Do not execute diagnostic commands automatically unless explicitly authorized by the configured tool policy.

## 17. Prompt Templates

Support reusable task-specific prompts.

Suggested structure:

```text
prompts/
├── coding/
│   ├── golang.md
│   ├── code-review.md
│   └── debugging.md
├── writing/
│   ├── technical-article.md
│   ├── proofreading.md
│   └── technical-review.md
└── troubleshooting/
    ├── linux.md
    ├── kubernetes.md
    └── gpu.md
```

Users should be able to select a task template without manually repeating system instructions.

Prompt templates must remain editable.

Avoid embedding large, duplicated prompts in application source code.

## 18. Token Usage and Cost Control

Usage tracking should include:

- Provider.
- Model.
- Request timestamp.
- Input tokens.
- Output tokens.
- Total tokens.
- Request duration.
- Request status.
- Tool-call count.
- Agent iteration count.

Requirements:

- Use provider-reported usage when available.
- Clearly identify estimated token counts.
- Never claim estimated counts are exact.
- Keep pricing configurable.
- Do not hardcode provider pricing.
- Support local usage history.
- Track Agent tool-call overhead.
- Avoid repeated tool discovery when metadata can safely be reused.
- Avoid unnecessary Agent iterations.

Retries must be bounded.

Do not automatically retry non-idempotent operations without considering duplicate execution and billing.

## 19. File and Workspace Safety

File access must be controlled.

Requirements:

- Respect .gitignore.
- Support configurable exclusions.
- Avoid reading credentials and secret files.
- Avoid reading unrelated directories.
- Limit file sizes.
- Handle binary files safely.
- Preserve file encodings where possible.

Sensitive files should be excluded by default, including:

- .env
- Private keys.
- Credential files.
- Tokens and secrets.
- Local configuration containing credentials.

Future file editing features must:

1. Show the proposed change.
2. Explain the modification.
3. Require explicit confirmation.
4. Preserve the original file when practical.
5. Avoid modifying unrelated files.

## 20. Error Handling

Handle at least:

- Missing API keys.
- Invalid configuration.
- Unsupported models.
- Authentication failures.
- Rate limiting.
- Provider account restrictions.
- Request timeouts.
- Network errors.
- Invalid API responses.
- Streaming interruptions.
- Context cancellation.
- MCP connection failures.
- MCP tool discovery failures.
- MCP invocation errors.
- Agent iteration limits.

Errors should include useful context without exposing credentials.

Do not silently ignore errors.

Provider errors should be distinguishable from MCP Server errors.

## 21. Testing

All new functionality should include tests.

Prioritize:

- Configuration parsing.
- Model selection.
- Provider request construction.
- Response parsing.
- Streaming behavior.
- Tool-call normalization.
- MCP connection lifecycle.
- MCP tool discovery.
- MCP tool invocation.
- Tool permission checks.
- Agent execution loop.
- Agent iteration limits.
- Session management.
- Context management.
- File filtering.
- Usage statistics.

Use httptest for HTTP integration tests.

Unit tests must not require real API credentials or external MCP Servers.

Provide mock MCP Servers for testing.

Live API tests must be optional.

## 22. Code Quality

Follow standard Go conventions.

Before completing changes:

```bash
go fmt ./...
go vet ./...
go test ./...
```

Requirements:

- Use context.Context for network operations.
- Keep functions focused.
- Avoid global mutable state.
- Wrap errors with useful context.
- Avoid unnecessary interfaces.
- Document exported APIs.
- Handle resources correctly.
- Avoid goroutine leaks.
- Keep code readable and maintainable.

Do not claim tests passed unless they were actually executed.

## 23. Development Workflow

Before implementing a feature:

1. Inspect the existing repository.
2. Read AGENTS.md and relevant documentation.
3. Understand existing architecture.
4. Identify the smallest valid implementation.
5. Avoid unrelated refactoring.

After implementing:

1. Format the code.
2. Run tests.
3. Run static checks.
4. Update documentation.
5. Update CHANGELOG.md when appropriate.

Do not introduce breaking configuration changes without documentation.

Do not modify unrelated files.

Keep implementation status and roadmap status separate.

Never describe planned features as implemented features.

## 24. Roadmap

### V0.1 — Basic LLM Client

- Configuration loading.
- Gemini provider.
- Model selection.
- One-shot questions.
- Basic CLI.
- Basic generation.

### V0.2 — Interactive Assistant

- Streaming responses.
- Multi-turn conversations.
- Session management.
- Model switching.
- Ctrl+C handling.

### V0.3 — Multi-Provider

- OpenAI provider.
- Anthropic provider.
- Provider registration.
- Model configuration.

### V0.4 — Context and Usage

- Token usage tracking.
- Request statistics.
- Context management.
- File input.
- Prompt templates.

### V0.5 — MCP Client

- MCP configuration.
- stdio transport.
- Streamable HTTP transport.
- Server connection management.
- Tool discovery.
- Tool invocation.
- Tool permission configuration.

### V0.6 — Agent Runtime

- Model tool calling.
- Agent execution loop.
- Tool result processing.
- Execution limits.
- Permission checks.
- Execution traces.

### V0.7 — Engineering Assistant

- Project source code analysis.
- Go coding assistance.
- Technical article writing.
- Code review.
- Linux troubleshooting.
- Kubernetes troubleshooting.
- GPU troubleshooting.

### Future — Advanced Capabilities

- Controlled file editing.
- Additional MCP integrations.
- Optional shell execution.
- Advanced Agent workflows.
- Kraken AI Platform integration.
- Specialized AI Infra diagnostic tools.

Only implement features when there is a concrete requirement.

## 25. Non-Goals

Kraken LLM is not intended to become:

- An LLM hosting platform.
- An LLM gateway.
- An unauthorized third-party model aggregation service.
- A distributed task orchestration platform.
- A vector database.
- A full RAG platform.
- A complex multi-agent framework.
- A replacement for Kubernetes.
- A replacement for existing IDEs.

Avoid expanding project scope without a clear practical benefit.

## 26. Final Principles

Kraken LLM should remain a lightweight, reliable and extensible AI engineering assistant.

The highest priorities are:

1. Convenient model invocation.
2. Easy provider and model switching.
3. Direct official API integration.
4. MCP-based external tool integration.
5. Practical coding assistance.
6. Technical writing assistance.
7. Infrastructure troubleshooting.
8. Efficient context management.
9. Controlled token consumption.
10. Safe Agent execution.
11. Minimal dependencies.
12. Maintainable Go code.

Always prefer a simple, reliable and practical implementation over unnecessary architectural complexity.
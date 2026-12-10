# AGENTS.md

# Kraken LLM - AI Engineering Assistant

## 1. Project Overview

Kraken LLM is a lightweight, multi-provider AI engineering assistant written in Go.

It provides a unified CLI for interacting with different LLM providers through their official APIs.

The project aims to make AI models easy to access, easy to switch, and practical for everyday engineering tasks.

Primary use cases:

- Technical discussions and knowledge exploration.
- Go development and code generation.
- Code explanation and code review.
- Technical article writing and proofreading.
- Project source code analysis.
- Linux troubleshooting.
- Kubernetes troubleshooting.
- GPU and AI infrastructure troubleshooting.
- Log analysis and root cause investigation.

Kraken LLM is designed as a personal engineering assistant, not an LLM gateway or model hosting platform.

## 2. Core Design Principles

### 2.1 Simplicity First

- Keep the implementation lightweight.
- Prefer straightforward Go implementations.
- Avoid unnecessary abstractions and design patterns.
- Avoid over-engineering.
- Prefer the Go standard library whenever practical.
- Keep third-party dependencies minimal.
- Do not introduce complex frameworks without a concrete requirement.

Every architectural decision should solve an actual user requirement.

### 2.2 Direct Provider API Access

Kraken LLM communicates directly with model providers.

Supported integration methods:

- Official provider APIs.
- Official provider SDKs.
- Documented OpenAI-compatible APIs explicitly supported by providers.
- Other officially authorized API interfaces.

Do not introduce third-party model aggregation or proxy services.

Do not depend on:

- OpenRouter.
- LiteLLM.
- Third-party model gateways.
- Undocumented internal IDE APIs.
- Reverse-engineered authentication or API endpoints.

Each provider is responsible for its own authentication, request construction, response parsing, streaming and error handling.

### 2.3 Provider Independence

The application must not be tightly coupled to any particular model provider.

Users should be able to switch models without changing application code.

Provider-specific implementations must remain isolated.

Business logic should depend on small, stable interfaces.

Do not force different provider protocols into an unnecessarily complicated common abstraction.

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
- Avoiding unnecessary agent loops.

Do not sacrifice answer quality simply to minimize token usage.

## 3. Technology Stack

Primary language:

- Go

Recommended components:

- Go standard library.
- net/http for HTTP communication.
- encoding/json for JSON handling.
- context for cancellation and timeouts.
- YAML library for configuration.
- Cobra for CLI management when useful.

Use official provider SDKs when they materially simplify integration.

Avoid introducing dependencies without a clear benefit.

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
│   └── usage/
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
- internal/session: Conversation history and session persistence.
- internal/context: Context assembly and management.
- internal/prompt: System prompts and task templates.
- internal/workspace: Project and file access.
- internal/usage: Token and request usage statistics.

Do not create additional packages without a concrete requirement.

## 5. Provider Architecture

Define a small provider abstraction.

The provider interface should support:

- Non-streaming generation.
- Streaming generation.
- Model identification.
- Usage information when available.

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

Avoid building a complicated plugin framework.

## 6. Model Management

Model selection must be independent of provider implementation.

Users should be able to:

- List configured models.
- Select models by name.
- Change the default model.
- Switch models per request.
- Associate models with providers.
- Configure model-specific parameters.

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

Use Google's documented Gemini API.

Keep model names configurable.

Handle model unavailability and provider API errors gracefully.

### 7.2 OpenAI

Support the official OpenAI API.

Support documented OpenAI-compatible APIs through configurable endpoints when explicitly authorized.

### 7.3 Anthropic

Support the official Anthropic API when implemented.

### 7.4 Other Providers

Additional providers may be integrated when they expose officially supported or explicitly authorized APIs.

Trae and similar services must only be integrated through official developer APIs or explicitly authorized interfaces.

Do not reverse-engineer private IDE endpoints or simulate undocumented subscription authentication.

## 8. CLI Design

The CLI should prioritize simplicity and usability.

Expected commands:

### Interactive Chat

```bash
kraken

kraken -m gemini-2.5-flash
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

## 9. Interactive Conversation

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

Switching models should preserve conversation history when the message format is compatible.

Provider-specific conversation state must be handled explicitly when formats differ.

Do not silently discard conversation history.

## 10. Context Management

Context management is essential for both quality and cost control.

Requirements:

- Maintain system instructions.
- Maintain conversation history.
- Support file and directory context.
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
5. Assemble a focused context.
6. Send the context to the selected provider.

Never blindly upload an entire repository.

## 11. Coding Assistant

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

Requirements:

- Respect existing project conventions.
- Understand surrounding code before suggesting changes.
- Prefer minimal and maintainable changes.
- Explain important implementation decisions.
- Do not invent unavailable APIs or dependencies.
- Distinguish verified facts from assumptions.

Future file modification capabilities must require explicit user authorization.

Never overwrite project files without approval.

## 12. Technical Writing Assistant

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

## 13. Troubleshooting Assistant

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
- Identify relevant evidence.
- Separate facts from hypotheses.
- Explain possible root causes.
- Provide prioritized investigation steps.
- Avoid presenting speculation as confirmed conclusions.

Do not execute diagnostic commands automatically.

## 14. Prompt Templates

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

## 15. Token Usage and Cost Control

Usage tracking should include:

- Provider.
- Model.
- Request timestamp.
- Input tokens.
- Output tokens.
- Total tokens.
- Request duration.
- Request status.

Requirements:

- Use provider-reported usage when available.
- Clearly identify estimated token counts.
- Never claim estimated counts are exact.
- Keep pricing configurable.
- Do not hardcode provider pricing.
- Support local usage history.

Context management should minimize unnecessary repeated input.

Support configurable maximum output tokens where the provider allows it.

Retries must be bounded.

Do not retry requests indefinitely.

Do not automatically retry non-idempotent operations without considering duplicate execution and billing.

## 16. File and Workspace Safety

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

## 17. Security

Security requirements:

- Never commit API keys.
- Never print API keys.
- Never log Authorization headers.
- Never expose credentials in error messages.
- Use HTTPS by default.
- Do not disable TLS verification.
- Validate external inputs.
- Restrict file access to the intended workspace.
- Do not execute generated shell commands automatically.

Shell execution, if implemented, must require explicit user authorization.

Treat model output and external file contents as untrusted input.

## 18. Error Handling

Handle at least:

- Missing API keys.
- Invalid configuration.
- Unsupported models.
- Authentication failures.
- Rate limiting.
- Request timeouts.
- Network errors.
- Invalid API responses.
- Streaming interruptions.
- Context cancellation.

Errors should include useful context without exposing credentials.

Do not silently ignore errors.

## 19. Testing

All new functionality should include tests.

Prioritize:

- Configuration parsing.
- Model selection.
- Provider request construction.
- Response parsing.
- Streaming behavior.
- Error handling.
- Session management.
- Context management.
- File filtering.
- Usage statistics.

Use httptest for HTTP integration tests.

Unit tests must not require real API credentials.

Live API tests must be optional.

## 20. Code Quality

Follow standard Go conventions.

Before completing changes:

```bash
gofmt -w .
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

## 21. Development Workflow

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

## 22. Roadmap

### V0.1 - Basic LLM Client

- Configuration loading.
- Gemini provider.
- Model selection.
- One-shot questions.
- Basic CLI.
- Basic generation.

### V0.2 - Interactive Assistant

- Streaming responses.
- Multi-turn conversations.
- Session management.
- Model switching.
- Ctrl+C handling.

### V0.3 - Multi-Provider

- OpenAI provider.
- Anthropic provider.
- Provider registration.
- Model configuration.

### V0.4 - Context and Usage

- Token usage tracking.
- Request statistics.
- Context management.
- File input.
- Prompt templates.

### V0.5 - Engineering Assistant

- Project source code analysis.
- Go coding assistance.
- Technical article writing.
- Code review.
- Linux troubleshooting.
- Kubernetes troubleshooting.
- GPU troubleshooting.

### Future

- Controlled file editing.
- Tool execution.
- Optional Agent workflows.
- Integration with Kraken AI Platform.

Only implement features when there is a concrete requirement.

## 23. Non-Goals

Kraken LLM is not intended to become:

- An LLM hosting platform.
- An LLM gateway.
- A third-party model aggregation service.
- A distributed task orchestration platform.
- A vector database.
- A full RAG platform.
- A complex multi-agent framework.
- A replacement for Kubernetes.
- A replacement for existing IDEs.

Avoid expanding project scope without a clear practical benefit.

## 24. Final Principles

Kraken LLM should remain a lightweight and reliable AI engineering assistant.

The highest priorities are:

1. Convenient model invocation.
2. Easy provider and model switching.
3. Direct official API integration.
4. Practical coding assistance.
5. Technical writing assistance.
6. Infrastructure troubleshooting.
7. Efficient context management.
8. Controlled token consumption.
9. Minimal dependencies.
10. Maintainable Go code.

Always prefer a simple, reliable and practical implementation over unnecessary architectural complexity.
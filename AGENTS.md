# AGENTS.md — AI Coding Agent Guidance

This file provides context for AI coding agents working on the OpenModelProvider codebase.

## Project Basics

- **Module path:** `github.com/cbrnrd/openmodelprovider`
- **Go version:** 1.25
- **Build:** `make build`
- **Test:** `make test` (or `go test -race ./...`)

## Architecture

OpenModelProvider is a unified LLM gateway that routes requests to one of three backend providers using their official SDKs:

- **OpenAI** (`pkg/provider/openai/`)
- **Anthropic** (`pkg/provider/anthropic/`)
- **Vertex AI** (`pkg/provider/vertex/`)

## Key Patterns

- **Provider registration:** Providers self-register via `init()` functions triggered by blank imports in `cmd/openmodelprovider/main.go`. Do NOT modify this pattern.
- **Core types:** `Request`, `Response`, `Message`, and the `Provider`/`StreamingProvider` interfaces are defined in `pkg/omp/provider.go`.
- **HTTP server:** `pkg/api/handler.go` uses the `chi` router.
- **Routing modes:**
  - Header-based: `X-Model-Provider` header selects the provider.
  - App-based: `/v1/apps/{app}/` routes select the provider via app configuration.
- **Authentication:** `pkg/auth` middleware supports Bearer tokens, mutual TLS (mTLS), and OAuth2/JWT.
- **Request validation:** `Request.Validate()` in `pkg/omp/validate.go`.
- **Retry with backoff:** `pkg/omp/retry.go`.
- **Configuration:** YAML config loaded in `pkg/config/config.go`.
- **Metrics:** Prometheus metrics in `pkg/metrics/`.

## Testing Patterns

- Use `stubProvider` and `stubStreamProvider` for unit tests that need a provider.
- Use `httptest` for handler/integration tests.
- Use table-driven tests for validation and transformation logic.

## Important Conventions

- Always run `go test -race ./...` before considering work complete.
- Follow existing code style and patterns.
- Use `zap` for structured logging.
- Use `chi` middleware patterns for HTTP concerns.
- Provider implementations must map to/from `omp` types. Never expose SDK-specific types outside the provider package.

## Do NOT

- Modify the provider `init()` registration pattern.
- Add new dependencies without verifying compatibility with existing SDK versions.

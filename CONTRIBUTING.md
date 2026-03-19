# Contributing to OpenModelProvider

Thank you for your interest in contributing! This guide will help you get started.

## Prerequisites

- [Go 1.25+](https://go.dev/dl/)
- [make](https://www.gnu.org/software/make/)

## Getting Started

1. Fork the repository on GitHub.
2. Clone your fork:
   ```bash
   git clone https://github.com/<your-username>/openmodelprovider.git
   cd openmodelprovider
   ```
3. Run the tests to make sure everything works:
   ```bash
   make test
   ```

## Development Workflow

The `Makefile` provides the following targets:

| Command      | Description                        |
|--------------|------------------------------------|
| `make build` | Build the binary                   |
| `make test`  | Run tests with race detection      |
| `make lint`  | Run golangci-lint                  |
| `make fmt`   | Format code with gofmt             |
| `make vet`   | Run go vet                         |
| `make tidy`  | Run go mod tidy                    |

## Code Style

- Follow existing patterns and conventions in the codebase.
- Run `gofmt` to format your code.
- Run `go vet` and `golangci-lint` to catch common issues.

## Testing

- Run the full test suite with race detection:
  ```bash
  go test -race ./...
  ```
- Write tests for all new features and bug fixes.
- Follow existing test patterns:
  - **Table-driven tests** for functions with multiple input/output cases.
  - **Stub providers** (`stubProvider`, `stubStreamProvider`) for testing provider logic without external dependencies.

## Pull Request Process

1. **Describe what and why** — Clearly explain the change and the motivation behind it.
2. **Reference issues** — Link to any related issues (e.g., `Fixes #42`).
3. **Keep PRs focused** — Each PR should address a single concern. Avoid mixing unrelated changes.
4. **Ensure CI passes** — All tests and linters must pass before a PR will be reviewed.

## Adding a New Provider

1. Create a new package under `pkg/provider/<name>/`.
2. Implement the `omp.Provider` interface (and optionally `omp.StreamingProvider` for streaming support).
3. Self-register the provider via an `init()` function that checks for the required environment variable(s):
   ```go
   func init() {
       if os.Getenv("MY_PROVIDER_API_KEY") != "" {
           omp.RegisterProvider("myprovider", NewProvider())
       }
   }
   ```
4. Add a blank import in `cmd/openmodelprovider/main.go`:
   ```go
   _ "github.com/cbrnrd/openmodelprovider/pkg/provider/myprovider"
   ```

## Project Structure

```
cmd/openmodelprovider/   Main entry point
pkg/omp/                 Core types (Request, Response, Message, Provider interface)
pkg/api/                 HTTP handlers and server
pkg/provider/            Provider implementations
  openai/                  OpenAI provider
  anthropic/               Anthropic provider
  vertex/                  Vertex AI provider
pkg/auth/                Authentication and authorization
pkg/config/              YAML configuration loading
pkg/metrics/             Prometheus metrics
```

## Code of Conduct

Please be respectful and constructive in all interactions. We are all here to build something useful together.

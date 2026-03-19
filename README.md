# openmodelprovider

A lightweight API gateway that provides a unified interface for multiple LLM providers. Route requests to OpenAI, Anthropic, or Vertex AI through a single endpoint — switch providers with a header, not a code change.

## Features

- **Unified API** — Single request/response format across all providers
- **Named apps** — Define app names (e.g. `fast`, `smart`) that map to a provider + model, then call `/v1/apps/fast/complete`
- **Tool calling** — Unified function calling across all providers
- **Multimodal** — Send images (URL or base64) alongside text for vision models
- **Streaming** — Server-Sent Events (SSE) for all supported providers
- **Provider fallbacks** — Ordered fallback chain per app when the primary provider fails
- **Retries** — Exponential backoff with jitter for transient failures
- **Authentication** — Bearer tokens, mTLS, and OAuth2/JWT with per-entity usage limits
- **Authorization** — Per-app RBAC with admin role bypass
- **Hot reload** — Update app config via SIGHUP or `POST /v1/admin/reload`
- **Observability** — Prometheus metrics for HTTP, provider, token, and auth events
- **Graceful shutdown** — Drains in-flight requests on SIGTERM/SIGINT

## Supported Providers

| Provider | Env Variables | Streaming |
|----------|--------------|-----------|
| OpenAI | `OPENAI_API_KEY` | ✅ |
| Anthropic | `ANTHROPIC_API_KEY` | ✅ |
| Vertex AI (Gemini) | `GOOGLE_CLOUD_PROJECT`, `GOOGLE_CLOUD_LOCATION` (uses ADC) | ✅ |

## Quick Start

### Docker

```bash
docker build -t openmodelprovider .

docker run -p 8080:8080 \
  -e OPENAI_API_KEY=sk-... \
  -e ANTHROPIC_API_KEY=sk-ant-... \
  -e CONFIG_FILE=/etc/omp/config.yaml \
  -v ./config.yaml:/etc/omp/config.yaml \
  openmodelprovider
```

### From Source

```bash
make build
CONFIG_FILE=config.yaml OPENAI_API_KEY=sk-... bin/openmodelprovider
```

## Configuration

### Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `LISTEN_ADDR` | Address and port to listen on | `:8080` |
| `CONFIG_FILE` | Path to YAML config file for app definitions | — |
| `SHUTDOWN_TIMEOUT` | Graceful shutdown deadline | `15s` |
| `OPENAI_API_KEY` | OpenAI API key (enables the `openai` provider) | — |
| `ANTHROPIC_API_KEY` | Anthropic API key (enables the `anthropic` provider) | — |
| `GOOGLE_CLOUD_PROJECT` | GCP project ID (required for `vertex` provider) | — |
| `GOOGLE_CLOUD_LOCATION` | GCP region, e.g. `us-central1` (required for `vertex` provider) | — |

Providers are only registered if their required env vars are set. The Vertex provider uses [Application Default Credentials](https://cloud.google.com/docs/authentication/application-default-credentials).

### App Configuration (YAML)

Define named apps that map to a provider and model. Callers use the app name in the URL and don't need to know the underlying provider or model. See [`config.example.yaml`](config.example.yaml) for a full example.

```yaml
apps:
  fast:
    provider: openai
    model: gpt-4o-mini
  smart:
    provider: anthropic
    model: claude-sonnet-4-20250514
    timeout: 60s
    max_retries: 3
    fallbacks:
      - provider: openai
        model: gpt-4o
```

### Authentication & Authorization

Authentication is optional. When `auth.required` is `true`, all requests (except `/healthz`) must authenticate. Three methods are supported and can be combined:

- **Bearer tokens** — Static pre-shared tokens with subject, roles, and optional usage limits
- **Mutual TLS (mTLS)** — Client certificate fingerprint mapping
- **OAuth2/JWT** — JWKS-based token validation with configurable role claims

Per-app RBAC restricts access via `allowed_roles`. A global `admin_role` bypasses all checks. See [`config.example.yaml`](config.example.yaml) for configuration details.

## API

See the full [API Reference](docs/API.md) and [OpenAPI spec](docs/openapi.yaml).

### Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/v1/complete` | Completion (header-based provider selection) |
| `POST` | `/v1/stream` | Streaming completion (SSE) |
| `POST` | `/v1/apps/{app}/complete` | Completion via named app |
| `POST` | `/v1/apps/{app}/stream` | Streaming completion via named app |
| `GET` | `/v1/apps` | List registered apps |
| `GET` | `/v1/providers` | List registered providers |
| `POST` | `/v1/admin/reload` | Hot reload configuration |
| `GET` | `/healthz` | Liveness probe |
| `GET` | `/readyz` | Readiness probe |
| `GET` | `/metrics` | Prometheus metrics |

### Quick Example

```bash
# Header-based routing
curl -X POST http://localhost:8080/v1/complete \
  -H "Content-Type: application/json" \
  -H "X-Model-Provider: openai" \
  -d '{"model": "gpt-4o", "messages": [{"role": "user", "content": "Hello!"}]}'

# App-based routing
curl -X POST http://localhost:8080/v1/apps/smart/complete \
  -H "Content-Type: application/json" \
  -d '{"messages": [{"role": "user", "content": "Hello!"}]}'
```

## Development

```bash
make build    # Build the binary
make test     # Run tests with race detection
make lint     # Run golangci-lint
make fmt      # Format code
make vet      # Run go vet
make tidy     # Tidy module dependencies
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for development guidelines.

## License

MIT

# openmodelprovider

A lightweight API gateway service that provides a unified interface for interacting with multiple LLM providers. Route requests to OpenAI, Anthropic, or any OpenAI-compatible API through a single endpoint — switch providers with a header, not a code change.

## Features

- **Unified API** — Single request/response format across all providers
- **Named apps** — Define app names (e.g. `fast`, `smart`) that map to a provider + model, then call `/v1/apps/fast/complete` — callers never need to know the underlying provider
- **Tool calling** — Define function tools in requests; the model can invoke them and you return results — works across all providers with a unified format
- **Multimodal support** — Send images (URL or base64) alongside text in messages for vision models
- **Streaming support** — Server-Sent Events (SSE) streaming for all supported providers
- **Provider selection at request time** — Choose your provider per-request via URL slug or `X-Model-Provider` header
- **OpenAI-compatible API support** — Connect to any service that implements the OpenAI API format
- **Authentication** — Bearer tokens, mTLS, and OAuth2/JWT with per-entity roles and usage limits
- **Authorization** — Per-app role-based access control with admin role bypass and global route restrictions
- **YAML configuration** — Define app-to-model mappings in a config file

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
| `OPENAI_API_KEY` | OpenAI API key (enables the `openai` provider) | — |
| `ANTHROPIC_API_KEY` | Anthropic API key (enables the `anthropic` provider) | — |
| `GOOGLE_CLOUD_PROJECT` | GCP project ID (required for `vertex` provider) | — |
| `GOOGLE_CLOUD_LOCATION` | GCP region, e.g. `us-central1` (required for `vertex` provider) | — |

Providers are only registered if their required env vars are set. The Vertex provider uses [Application Default Credentials](https://cloud.google.com/docs/authentication/application-default-credentials) — run `gcloud auth application-default login` locally or use a service account in production.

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
  vision:
    provider: vertex
    model: gemini-2.0-flash
```

### Authentication

Authentication is optional by default. When `auth.required` is `true`, all requests (except `/healthz`) must authenticate via one of the configured methods. Each authenticated entity has a subject, roles, and optional usage limits.

#### Bearer Tokens

Static pre-shared tokens. Good for service-to-service auth.

```yaml
auth:
  required: true
  bearer:
    tokens:
      - token: "sk-omp-abc123"
        subject: "frontend-app"
        roles: ["reader"]
        limits:
          requests_per_minute: 60
          requests_per_day: 10000
```

Usage: `Authorization: Bearer sk-omp-abc123`

#### Mutual TLS (mTLS)

Authenticate clients by their certificate fingerprint. Requires TLS configuration.

```yaml
tls:
  cert_file: /etc/omp/server.crt
  key_file: /etc/omp/server.key

auth:
  required: true
  mtls:
    ca_file: /etc/omp/client-ca.pem
    clients:
      - fingerprint: "sha256:a1b2c3d4..."
        subject: "backend-service"
        roles: ["admin"]
```

#### OAuth2/JWT

Validate JWT tokens against a JWKS endpoint. Supports issuer and audience validation with configurable role claims.

```yaml
auth:
  required: true
  oauth2:
    issuer: "https://auth.example.com"
    jwks_url: "https://auth.example.com/.well-known/jwks.json"
    audience: "openmodelprovider"
    role_claim: "roles"
    default_limits:
      requests_per_minute: 30
      requests_per_day: 5000
```

Multiple auth methods can be configured simultaneously — the first successful match wins.

### Authorization

Authorization is layered on top of authentication using role-based access control (RBAC).

#### Per-App Role Restrictions

Each app can optionally specify `allowed_roles` — only authenticated callers with at least one of the listed roles may access the app. Apps without `allowed_roles` are accessible to any caller (including unauthenticated if `auth.required` is `false`).

```yaml
apps:
  internal:
    provider: anthropic
    model: claude-sonnet-4-20250514
    allowed_roles:
      - admin
      - backend-service
  public:
    provider: openai
    model: gpt-4o-mini
    # No allowed_roles — open to all authenticated callers
```

The `GET /v1/apps` endpoint automatically filters the response, only showing apps the caller is authorized to use.

#### Admin Role

An optional `admin_role` can be configured globally — any identity with this role bypasses all per-app restrictions.

```yaml
auth:
  required: true
  admin_role: admin
```

#### Global Provider Route Restrictions

The `auth.allowed_roles` setting restricts access to the header-based provider routes (`/v1/complete`, `/v1/stream`). When set, only callers with a matching role (or the admin role) can use these routes.

```yaml
auth:
  required: true
  admin_role: admin
  allowed_roles:
    - admin
    - operator
```

## API

### `POST /v1/complete`

Send a completion request to a provider.

```bash
curl -X POST http://localhost:8080/v1/complete \
  -H "Content-Type: application/json" \
  -H "X-Model-Provider: openai" \
  -d '{
    "model": "gpt-4o",
    "messages": [{"role": "user", "content": "Hello!"}]
  }'
```

#### Multimodal (Vision)

Send images alongside text using the content parts array format. Works with any provider that supports vision (OpenAI GPT-4o, Anthropic Claude, Gemini).

```bash
# Image URL
curl -X POST http://localhost:8080/v1/complete \
  -H "Content-Type: application/json" \
  -H "X-Model-Provider: openai" \
  -d '{
    "model": "gpt-4o",
    "messages": [{
      "role": "user",
      "content": [
        {"type": "text", "text": "What is in this image?"},
        {"type": "image_url", "image_url": {"url": "https://example.com/photo.jpg"}}
      ]
    }]
  }'

# Base64-encoded image
curl -X POST http://localhost:8080/v1/complete \
  -H "Content-Type: application/json" \
  -H "X-Model-Provider: anthropic" \
  -d '{
    "model": "claude-sonnet-4-20250514",
    "messages": [{
      "role": "user",
      "content": [
        {"type": "text", "text": "Describe this image"},
        {"type": "image_url", "image_url": {"url": "data:image/jpeg;base64,/9j/4AAQ..."}}
      ]
    }],
    "max_tokens": 1024
  }'
```

Messages can use either a plain string for `content` (text-only) or an array of content parts (multimodal). The `image_url` part accepts both regular URLs and base64 data URIs (`data:<mediatype>;base64,<data>`). An optional `detail` field (`"auto"`, `"low"`, `"high"`) controls image resolution for providers that support it.

#### Tool Calling (Function Calling)

Define tools the model can invoke. When the model decides to call a tool, the response contains `tool_calls` instead of text content. You execute the tool locally and send the result back as a `tool`-role message.

**Step 1 — Send tools with the request:**

```bash
curl -X POST http://localhost:8080/v1/complete \
  -H "Content-Type: application/json" \
  -H "X-Model-Provider: openai" \
  -d '{
    "model": "gpt-4o",
    "messages": [{"role": "user", "content": "What is the weather in NYC?"}],
    "tools": [
      {
        "name": "get_weather",
        "description": "Get the current weather for a city",
        "parameters": {
          "type": "object",
          "properties": {
            "city": {"type": "string", "description": "City name"}
          },
          "required": ["city"]
        }
      }
    ],
    "tool_choice": {"mode": "auto"}
  }'
```

**Response — model requests a tool call:**

```json
{
  "id": "resp-1",
  "model": "gpt-4o",
  "choices": [{
    "message": {"role": "assistant", "content": ""},
    "finish_reason": "tool_calls",
    "tool_calls": [{
      "id": "call_abc123",
      "name": "get_weather",
      "arguments": "{\"city\":\"NYC\"}"
    }]
  }]
}
```

**Step 2 — Send the tool result back:**

```bash
curl -X POST http://localhost:8080/v1/complete \
  -H "Content-Type: application/json" \
  -H "X-Model-Provider: openai" \
  -d '{
    "model": "gpt-4o",
    "messages": [
      {"role": "user", "content": "What is the weather in NYC?"},
      {
        "role": "assistant",
        "content": "",
        "tool_calls": [{"id": "call_abc123", "name": "get_weather", "arguments": "{\"city\":\"NYC\"}"}]
      },
      {
        "role": "tool",
        "tool_call_id": "call_abc123",
        "content": "{\"temperature\": 72, \"condition\": \"sunny\"}"
      }
    ]
  }'
```

**Response — model uses the tool result:**

```json
{
  "id": "resp-2",
  "model": "gpt-4o",
  "choices": [{
    "message": {"role": "assistant", "content": "It's currently 72°F and sunny in NYC."},
    "finish_reason": "stop"
  }]
}
```

The tool format is the same across all providers — openmodelprovider maps it to each SDK's native tool calling API. `tool_choice` supports `"auto"` (model decides), `"none"` (no tools), `"required"` (must call a tool), or a specific function name via `{"mode": "required", "function": "get_weather"}`.

### `POST /v1/stream`

Stream a completion response via Server-Sent Events.

```bash
curl -N -X POST http://localhost:8080/v1/stream \
  -H "Content-Type: application/json" \
  -H "X-Model-Provider: anthropic" \
  -d '{
    "model": "claude-sonnet-4-20250514",
    "messages": [{"role": "user", "content": "Hello!"}],
    "max_tokens": 256
  }'
```

### `POST /v1/apps/{app}/complete`

Send a completion request using a named app. The provider and model are determined by the app configuration — no header or model field needed.

```bash
curl -X POST http://localhost:8080/v1/apps/fast/complete \
  -H "Content-Type: application/json" \
  -d '{
    "messages": [{"role": "user", "content": "Hello!"}]
  }'
```

### `POST /v1/apps/{app}/stream`

Stream a completion response using a named app.

```bash
curl -N -X POST http://localhost:8080/v1/apps/smart/stream \
  -H "Content-Type: application/json" \
  -d '{
    "messages": [{"role": "user", "content": "Hello!"}]
  }'
```

### `GET /v1/apps`

List all registered apps and their provider/model mappings.

```bash
curl http://localhost:8080/v1/apps
```

### `GET /v1/providers`

List all registered providers.

```bash
curl http://localhost:8080/v1/providers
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

## License

MIT

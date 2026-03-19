# API Reference

Full API documentation for openmodelprovider.

## Table of Contents

- [Overview](#overview)
- [Authentication](#authentication)
- [Endpoints](#endpoints)
  - [POST /v1/complete](#post-v1complete)
  - [POST /v1/stream](#post-v1stream)
  - [POST /v1/apps/{app}/complete](#post-v1appsappcomplete)
  - [POST /v1/apps/{app}/stream](#post-v1appsappstream)
  - [GET /v1/apps](#get-v1apps)
  - [GET /v1/providers](#get-v1providers)
  - [GET /healthz](#get-healthz)
  - [GET /readyz](#get-readyz)
  - [GET /metrics](#get-metrics)
  - [POST /v1/admin/reload](#post-v1adminreload)
- [Multimodal (Vision)](#multimodal-vision)
- [Tool Calling](#tool-calling)
- [Streaming](#streaming)
- [Error Responses](#error-responses)

---

## Overview

openmodelprovider offers two routing modes for completion requests:

- **Header-based routing** — Use `/v1/complete` or `/v1/stream` and set the `X-Model-Provider` header to choose a provider (e.g. `openai`, `anthropic`, `vertex`). You must also specify the `model` in the request body.
- **App-based routing** — Use `/v1/apps/{app}/complete` or `/v1/apps/{app}/stream` with a named app defined in your YAML config. The provider and model are determined by the app configuration, so callers don't need to know the underlying provider or model.

All endpoints accept and return JSON. Streaming endpoints use Server-Sent Events (SSE).

---

## Authentication

Authentication is optional by default. When enabled (`auth.required: true` in the config), all requests except `GET /healthz` must include valid credentials.

For bearer token authentication, pass the token in the `Authorization` header:

```
Authorization: Bearer sk-omp-abc123
```

Other supported methods include mutual TLS (mTLS) and OAuth2/JWT. See the [main README](../README.md#authentication) for full configuration details.

---

## Endpoints

### `POST /v1/complete`

Send a completion request to a provider selected via the `X-Model-Provider` header.

**Headers:**

| Header             | Required | Description                                      |
|--------------------|----------|--------------------------------------------------|
| `Content-Type`     | Yes      | Must be `application/json`                       |
| `X-Model-Provider` | Yes      | Provider name (`openai`, `anthropic`, `vertex`)  |
| `Authorization`    | If auth enabled | Bearer token                            |

**Request Body:**

| Field        | Type            | Required | Description                                      |
|--------------|-----------------|----------|--------------------------------------------------|
| `model`      | string          | Yes      | Model name (e.g. `gpt-4o`, `claude-sonnet-4-20250514`) |
| `messages`   | array           | Yes      | Array of message objects with `role` and `content` |
| `max_tokens` | integer         | No       | Maximum tokens to generate                       |
| `tools`      | array           | No       | Tool definitions for function calling             |
| `tool_choice`| object/string   | No       | Tool selection mode                               |

**Response Body:**

```json
{
  "id": "resp-1",
  "model": "gpt-4o",
  "choices": [{
    "message": {"role": "assistant", "content": "Hello! How can I help you?"},
    "finish_reason": "stop"
  }]
}
```

**Example:**

```bash
curl -X POST http://localhost:8080/v1/complete \
  -H "Content-Type: application/json" \
  -H "X-Model-Provider: openai" \
  -d '{
    "model": "gpt-4o",
    "messages": [{"role": "user", "content": "Hello!"}]
  }'
```

---

### `POST /v1/stream`

Stream a completion response via Server-Sent Events. Uses the same request format as `/v1/complete`.

**Headers:**

| Header             | Required | Description                                      |
|--------------------|----------|--------------------------------------------------|
| `Content-Type`     | Yes      | Must be `application/json`                       |
| `X-Model-Provider` | Yes      | Provider name (`openai`, `anthropic`, `vertex`)  |
| `Authorization`    | If auth enabled | Bearer token                            |

**Request Body:** Same as [`POST /v1/complete`](#post-v1complete).

**Response:** SSE stream (see [Streaming](#streaming) section).

**Example:**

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

---

### `POST /v1/apps/{app}/complete`

Send a completion request using a named app. The provider and model are determined by the app configuration — no `X-Model-Provider` header or `model` field needed.

**Path Parameters:**

| Parameter | Description              |
|-----------|--------------------------|
| `app`     | App name from the config |

**Headers:**

| Header          | Required        | Description                |
|-----------------|-----------------|----------------------------|
| `Content-Type`  | Yes             | Must be `application/json` |
| `Authorization` | If auth enabled | Bearer token               |

**Request Body:**

| Field      | Type  | Required | Description                                        |
|------------|-------|----------|----------------------------------------------------|
| `messages` | array | Yes      | Array of message objects with `role` and `content`  |

**Response Body:** Same format as [`POST /v1/complete`](#post-v1complete).

**Example:**

```bash
curl -X POST http://localhost:8080/v1/apps/fast/complete \
  -H "Content-Type: application/json" \
  -d '{
    "messages": [{"role": "user", "content": "Hello!"}]
  }'
```

---

### `POST /v1/apps/{app}/stream`

Stream a completion response using a named app.

**Path Parameters:**

| Parameter | Description              |
|-----------|--------------------------|
| `app`     | App name from the config |

**Headers:**

| Header          | Required        | Description                |
|-----------------|-----------------|----------------------------|
| `Content-Type`  | Yes             | Must be `application/json` |
| `Authorization` | If auth enabled | Bearer token               |

**Request Body:** Same as [`POST /v1/apps/{app}/complete`](#post-v1appsappcomplete).

**Response:** SSE stream (see [Streaming](#streaming) section).

**Example:**

```bash
curl -N -X POST http://localhost:8080/v1/apps/smart/stream \
  -H "Content-Type: application/json" \
  -d '{
    "messages": [{"role": "user", "content": "Hello!"}]
  }'
```

---

### `GET /v1/apps`

List all registered apps and their provider/model mappings. When authentication is enabled, the response is filtered to only show apps the caller is authorized to use.

**Response Body:**

```json
{
  "apps": {
    "fast": {"provider": "openai", "model": "gpt-4o-mini"},
    "smart": {"provider": "anthropic", "model": "claude-sonnet-4-20250514"}
  }
}
```

**Example:**

```bash
curl http://localhost:8080/v1/apps
```

---

### `GET /v1/providers`

List all registered providers.

**Response Body:**

```json
{
  "providers": ["openai", "anthropic", "vertex"]
}
```

**Example:**

```bash
curl http://localhost:8080/v1/providers
```

---

### `GET /healthz`

Liveness probe. Always returns `200 OK` if the server is running. This endpoint is exempt from authentication.

**Response:** `200 OK` with a plain text body (`.`).

**Example:**

```bash
curl http://localhost:8080/healthz
```

---

### `GET /readyz`

Readiness probe. Returns `200 OK` when at least one provider is registered, or `503 Service Unavailable` if no providers are available.

**Response:**

| Status | Body                                   |
|--------|----------------------------------------|
| `200`  | `ok`                                   |
| `503`  | `not ready: no providers registered`   |

**Example:**

```bash
curl http://localhost:8080/readyz
```

---

### `GET /metrics`

Prometheus metrics endpoint. Exposes HTTP request counts, latencies, provider request metrics, token usage, and fallback counts.

**Response:** Prometheus text exposition format (`text/plain`).

**Example:**

```bash
curl http://localhost:8080/metrics
```

---

### `POST /v1/admin/reload`

Reload the server configuration from disk. Requires admin access (subject to the same role restrictions as header-based provider routes).

**Response:**

| Status | Body                                        |
|--------|---------------------------------------------|
| `200`  | `{"status": "reloaded"}`                    |
| `503`  | `{"error": "reload not configured"}`        |
| `500`  | `{"error": "reload failed: ..."}`           |

**Example:**

```bash
curl -X POST http://localhost:8080/v1/admin/reload \
  -H "Authorization: Bearer sk-omp-admin-token"
```

---

## Multimodal (Vision)

Send images alongside text using the content parts array format. Works with any provider that supports vision (OpenAI GPT-4o, Anthropic Claude, Gemini).

Messages can use either a plain string for `content` (text-only) or an array of content parts (multimodal). The `image_url` part accepts both regular URLs and base64 data URIs (`data:<mediatype>;base64,<data>`). An optional `detail` field (`"auto"`, `"low"`, `"high"`) controls image resolution for providers that support it.

### Image URL

```bash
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
```

### Base64-Encoded Image

```bash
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

---

## Tool Calling

Define tools the model can invoke. When the model decides to call a tool, the response contains `tool_calls` instead of text content. You execute the tool locally and send the result back as a `tool`-role message.

The tool format is the same across all providers — openmodelprovider maps it to each SDK's native tool calling API.

### Step 1 — Send Tools with the Request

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

### Response — Model Requests a Tool Call

The model returns `finish_reason: "tool_calls"` with the tool invocation details:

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

### Step 2 — Send the Tool Result Back

Include the full conversation history with the assistant's `tool_calls` and a `tool`-role message containing the result:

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

### Response — Model Uses the Tool Result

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

### `tool_choice` Options

| Value                                              | Behavior                     |
|----------------------------------------------------|------------------------------|
| `{"mode": "auto"}`                                 | Model decides whether to call a tool |
| `"none"`                                           | No tools will be called      |
| `"required"`                                       | Model must call a tool       |
| `{"mode": "required", "function": "get_weather"}`  | Model must call the specified function |

---

## Streaming

Streaming endpoints (`/v1/stream`, `/v1/apps/{app}/stream`) return responses as **Server-Sent Events (SSE)**.

The response uses `Content-Type: text/event-stream` with `Cache-Control: no-cache` and `Connection: keep-alive` headers.

Each event is sent as a `data:` line containing a JSON object:

### Event Types

| Type                            | Description                              | Fields                          |
|---------------------------------|------------------------------------------|---------------------------------|
| `response.output_text.delta`    | A new text fragment from the model       | `delta` (string)                |
| `response.completed`            | The response is finished                 | `response` (full Response object) |
| `error`                         | The provider encountered an error mid-stream | `error` (string)            |

### Example SSE Stream

```
data: {"type":"response.output_text.delta","delta":"Hello"}
data: {"type":"response.output_text.delta","delta":" there!"}
data: {"type":"response.completed","response":{"id":"resp-1","model":"claude-sonnet-4-20250514","choices":[...]}}
```

Use `curl -N` (or `--no-buffer`) to disable output buffering when testing streaming endpoints.

---

## Error Responses

All errors are returned as JSON with the following format:

```json
{
  "error": "description of the error"
}
```

### HTTP Status Codes

| Status Code | Meaning                 | Common Causes                                                    |
|-------------|-------------------------|------------------------------------------------------------------|
| `400`       | Bad Request             | Missing `X-Model-Provider` header, unknown provider, invalid request body, invalid request fields |
| `401`       | Unauthorized            | Missing or invalid authentication credentials                    |
| `403`       | Forbidden               | Authenticated but not authorized for the requested app or route  |
| `404`       | Not Found               | Unknown app name in `/v1/apps/{app}/...`                         |
| `429`       | Too Many Requests       | Rate limit exceeded for the authenticated entity                 |
| `502`       | Bad Gateway             | Upstream provider returned an error                              |
| `503`       | Service Unavailable     | No providers registered (readyz), or reload not configured       |

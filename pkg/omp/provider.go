// Package omp provides a unified API for interacting with
// large language model providers such as OpenAI and Anthropic.
package omp

import (
	"context"
	"encoding/json"
	"fmt"
)

// Role represents the role of a message participant.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// ContentPartType identifies the kind of content part.
type ContentPartType string

const (
	ContentPartText     ContentPartType = "text"
	ContentPartImageURL ContentPartType = "image_url"
)

// ImageURL describes an image referenced by URL or base64 data URI.
type ImageURL struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"` // "auto", "low", or "high"
}

// ContentPart is a single part of a multimodal message.
type ContentPart struct {
	Type     ContentPartType `json:"type"`
	Text     string          `json:"text,omitempty"`
	ImageURL *ImageURL       `json:"image_url,omitempty"`
}

// Message represents a single message in a conversation. Content can be
// a plain string or an array of ContentPart values for multimodal messages.
// When marshaled to JSON, a text-only message produces {"content": "..."} and
// a multimodal message produces {"content": [...]}.
//
// For tool-role messages, ToolCallID identifies which tool call this result
// corresponds to.
type Message struct {
	Role    Role   `json:"role"`
	Content string `json:"-"`
	// ContentParts holds multimodal content parts. When non-nil, Content is
	// ignored during marshaling, and the message is serialized as an array.
	ContentParts []ContentPart `json:"-"`
	// ToolCallID is set on tool-role messages to link a result to a tool call.
	ToolCallID string `json:"tool_call_id,omitempty"`
	// ToolCalls is populated on assistant messages when the model invokes tools.
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
}

// IsMultimodal reports whether the message contains multimodal content parts.
func (m Message) IsMultimodal() bool {
	return len(m.ContentParts) > 0
}

// TextContent returns the concatenation of all text parts in the message.
// For plain text messages this returns Content directly.
func (m Message) TextContent() string {
	if !m.IsMultimodal() {
		return m.Content
	}
	var s string
	for _, p := range m.ContentParts {
		if p.Type == ContentPartText {
			s += p.Text
		}
	}
	return s
}

// MarshalJSON implements json.Marshaler. A message with ContentParts
// serializes content as an array; otherwise it serializes as a string.
func (m Message) MarshalJSON() ([]byte, error) {
	type msgAlias struct {
		Role       Role       `json:"role"`
		ToolCallID string     `json:"tool_call_id,omitempty"`
		ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	}
	if m.IsMultimodal() {
		return json.Marshal(struct {
			msgAlias
			Content []ContentPart `json:"content"`
		}{
			msgAlias: msgAlias{Role: m.Role, ToolCallID: m.ToolCallID, ToolCalls: m.ToolCalls},
			Content:  m.ContentParts,
		})
	}
	return json.Marshal(struct {
		msgAlias
		Content string `json:"content"`
	}{
		msgAlias: msgAlias{Role: m.Role, ToolCallID: m.ToolCallID, ToolCalls: m.ToolCalls},
		Content:  m.Content,
	})
}

// UnmarshalJSON implements json.Unmarshaler. It accepts content as either
// a string or an array of content part objects.
func (m *Message) UnmarshalJSON(data []byte) error {
	var raw struct {
		Role       Role            `json:"role"`
		Content    json.RawMessage `json:"content"`
		ToolCallID string          `json:"tool_call_id,omitempty"`
		ToolCalls  []ToolCall      `json:"tool_calls,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	m.Role = raw.Role
	m.ToolCallID = raw.ToolCallID
	m.ToolCalls = raw.ToolCalls

	if len(raw.Content) == 0 {
		return nil
	}

	// Determine if content is a string or array.
	switch raw.Content[0] {
	case '"':
		return json.Unmarshal(raw.Content, &m.Content)
	case '[':
		return json.Unmarshal(raw.Content, &m.ContentParts)
	default:
		return fmt.Errorf("omp: unexpected content type in message")
	}
}

// Tool defines a function tool that the model can call.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
	Strict      bool           `json:"strict,omitempty"`
}

// ToolCall represents a tool invocation requested by the model.
type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolChoiceMode controls how the model selects tools.
type ToolChoiceMode string

const (
	ToolChoiceAuto     ToolChoiceMode = "auto"
	ToolChoiceNone     ToolChoiceMode = "none"
	ToolChoiceRequired ToolChoiceMode = "required"
)

// ToolChoice specifies how the model should use tools. When Mode is set to
// a specific function name (not auto/none/required), that function is forced.
type ToolChoice struct {
	Mode     ToolChoiceMode `json:"mode"`
	Function string         `json:"function,omitempty"`
}

// Request represents a completion request to a provider.
type Request struct {
	Model       string      `json:"model"`
	Messages    []Message   `json:"messages"`
	MaxTokens   int         `json:"max_tokens,omitempty"`
	Temperature *float64    `json:"temperature,omitempty"`
	TopP        *float64    `json:"top_p,omitempty"`
	Stop        []string    `json:"stop,omitempty"`
	Tools       []Tool      `json:"tools,omitempty"`
	ToolChoice  *ToolChoice `json:"tool_choice,omitempty"`
}

// Choice represents a single completion choice returned by a provider.
type Choice struct {
	Message      Message    `json:"message"`
	FinishReason string     `json:"finish_reason"`
	ToolCalls    []ToolCall `json:"tool_calls,omitempty"`
}

// Usage reports token consumption for a request.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// Response represents a completion response from a provider.
type Response struct {
	ID      string   `json:"id"`
	Model   string   `json:"model"`
	Choices []Choice `json:"choices"`
	Usage   Usage    `json:"usage"`
}

// StreamEventType identifies the kind of streaming event.
type StreamEventType string

const (
	// EventTextDelta is emitted when there is a new text fragment.
	EventTextDelta StreamEventType = "response.output_text.delta"
	// EventCompleted is emitted when the response is finished.
	EventCompleted StreamEventType = "response.completed"
	// EventError is emitted when the provider encounters an error mid-stream.
	EventError StreamEventType = "error"
)

// StreamEvent represents a single event in a streaming response.
type StreamEvent struct {
	Type  StreamEventType `json:"type"`
	Delta string          `json:"delta,omitempty"`
	// Response is populated only for EventCompleted.
	Response *Response `json:"response,omitempty"`
	Error    string    `json:"error,omitempty"`
}

// Provider is the interface that all LLM providers must implement.
type Provider interface {
	// Complete sends a completion request and returns the response.
	Complete(ctx context.Context, req Request) (*Response, error)
}

// StreamingProvider is an optional interface that providers can implement
// to support streaming responses. Events are sent on the returned channel
// and the channel is closed when the stream ends.
type StreamingProvider interface {
	Provider
	// CompleteStream sends a completion request and returns a channel of
	// streaming events. The channel is closed when the stream is finished.
	CompleteStream(ctx context.Context, req Request) (<-chan StreamEvent, error)
}

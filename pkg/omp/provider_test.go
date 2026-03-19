package omp_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/cbrnrd/openmodelprovider/pkg/omp"
)

// stubProvider is a test double that returns a fixed response.
type stubProvider struct {
	resp *omp.Response
	err  error
}

func (s *stubProvider) Complete(_ context.Context, _ omp.Request) (*omp.Response, error) {
	return s.resp, s.err
}

// stubStreamProvider is a test double that implements StreamingProvider.
type stubStreamProvider struct {
	stubProvider
	events []omp.StreamEvent
}

func (s *stubStreamProvider) CompleteStream(_ context.Context, _ omp.Request) (<-chan omp.StreamEvent, error) {
	ch := make(chan omp.StreamEvent, len(s.events))
	for _, ev := range s.events {
		ch <- ev
	}
	close(ch)
	return ch, nil
}

func TestStreamingProviderInterface(t *testing.T) {
	var p omp.StreamingProvider = &stubStreamProvider{
		events: []omp.StreamEvent{
			{Type: omp.EventTextDelta, Delta: "Hi"},
			{Type: omp.EventCompleted, Response: &omp.Response{ID: "s1"}},
		},
	}

	ch, err := p.CompleteStream(context.Background(), omp.Request{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var got []omp.StreamEvent
	for ev := range ch {
		got = append(got, ev)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 events, got %d", len(got))
	}
	if got[0].Type != omp.EventTextDelta || got[0].Delta != "Hi" {
		t.Errorf("unexpected first event: %+v", got[0])
	}
	if got[1].Type != omp.EventCompleted {
		t.Errorf("unexpected second event: %+v", got[1])
	}
}

func TestMessageUnmarshalString(t *testing.T) {
	data := `{"role":"user","content":"hello"}`
	var m omp.Message
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if m.Role != omp.RoleUser {
		t.Errorf("role = %q, want %q", m.Role, omp.RoleUser)
	}
	if m.Content != "hello" {
		t.Errorf("content = %q, want %q", m.Content, "hello")
	}
	if m.IsMultimodal() {
		t.Error("expected non-multimodal message")
	}
}

func TestMessageUnmarshalMultimodal(t *testing.T) {
	data := `{
		"role": "user",
		"content": [
			{"type": "text", "text": "What is this?"},
			{"type": "image_url", "image_url": {"url": "https://example.com/img.png", "detail": "high"}}
		]
	}`
	var m omp.Message
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !m.IsMultimodal() {
		t.Fatal("expected multimodal message")
	}
	if len(m.ContentParts) != 2 {
		t.Fatalf("expected 2 parts, got %d", len(m.ContentParts))
	}
	if m.ContentParts[0].Type != omp.ContentPartText || m.ContentParts[0].Text != "What is this?" {
		t.Errorf("unexpected text part: %+v", m.ContentParts[0])
	}
	if m.ContentParts[1].Type != omp.ContentPartImageURL {
		t.Errorf("unexpected image part type: %v", m.ContentParts[1].Type)
	}
	if m.ContentParts[1].ImageURL.URL != "https://example.com/img.png" {
		t.Errorf("unexpected image URL: %s", m.ContentParts[1].ImageURL.URL)
	}
	if m.ContentParts[1].ImageURL.Detail != "high" {
		t.Errorf("unexpected detail: %s", m.ContentParts[1].ImageURL.Detail)
	}
	if m.TextContent() != "What is this?" {
		t.Errorf("TextContent() = %q, want %q", m.TextContent(), "What is this?")
	}
}

func TestMessageMarshalString(t *testing.T) {
	m := omp.Message{Role: omp.RoleAssistant, Content: "hi"}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal check: %v", err)
	}
	if got["content"] != "hi" {
		t.Errorf("expected string content, got %v", got["content"])
	}
}

func TestMessageMarshalMultimodal(t *testing.T) {
	m := omp.Message{
		Role: omp.RoleUser,
		ContentParts: []omp.ContentPart{
			{Type: omp.ContentPartText, Text: "describe"},
			{Type: omp.ContentPartImageURL, ImageURL: &omp.ImageURL{URL: "https://example.com/img.png"}},
		},
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal check: %v", err)
	}
	parts, ok := got["content"].([]any)
	if !ok {
		t.Fatalf("expected array content, got %T", got["content"])
	}
	if len(parts) != 2 {
		t.Fatalf("expected 2 parts, got %d", len(parts))
	}
}

func TestMessageRoundTrip(t *testing.T) {
	original := omp.Message{
		Role: omp.RoleUser,
		ContentParts: []omp.ContentPart{
			{Type: omp.ContentPartText, Text: "Look at this"},
			{Type: omp.ContentPartImageURL, ImageURL: &omp.ImageURL{URL: "data:image/png;base64,abc123"}},
		},
	}
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded omp.Message
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !decoded.IsMultimodal() {
		t.Fatal("expected multimodal after round-trip")
	}
	if len(decoded.ContentParts) != 2 {
		t.Fatalf("expected 2 parts, got %d", len(decoded.ContentParts))
	}
	if decoded.ContentParts[1].ImageURL.URL != "data:image/png;base64,abc123" {
		t.Errorf("unexpected URL after round-trip: %s", decoded.ContentParts[1].ImageURL.URL)
	}
}

func TestMessageUnmarshalToolRole(t *testing.T) {
	data := `{"role":"tool","content":"result data","tool_call_id":"call_123"}`
	var m omp.Message
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if m.Role != omp.RoleTool {
		t.Errorf("role = %q, want %q", m.Role, omp.RoleTool)
	}
	if m.Content != "result data" {
		t.Errorf("content = %q, want %q", m.Content, "result data")
	}
	if m.ToolCallID != "call_123" {
		t.Errorf("tool_call_id = %q, want %q", m.ToolCallID, "call_123")
	}
}

func TestMessageUnmarshalAssistantWithToolCalls(t *testing.T) {
	data := `{
		"role": "assistant",
		"content": "",
		"tool_calls": [
			{"id": "call_1", "name": "get_weather", "arguments": "{\"city\":\"NYC\"}"},
			{"id": "call_2", "name": "get_time", "arguments": "{}"}
		]
	}`
	var m omp.Message
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if m.Role != omp.RoleAssistant {
		t.Errorf("role = %q, want %q", m.Role, omp.RoleAssistant)
	}
	if len(m.ToolCalls) != 2 {
		t.Fatalf("expected 2 tool calls, got %d", len(m.ToolCalls))
	}
	if m.ToolCalls[0].Name != "get_weather" {
		t.Errorf("tool_calls[0].name = %q, want %q", m.ToolCalls[0].Name, "get_weather")
	}
	if m.ToolCalls[0].ID != "call_1" {
		t.Errorf("tool_calls[0].id = %q, want %q", m.ToolCalls[0].ID, "call_1")
	}
	if m.ToolCalls[1].Arguments != "{}" {
		t.Errorf("tool_calls[1].arguments = %q, want %q", m.ToolCalls[1].Arguments, "{}")
	}
}

func TestMessageMarshalToolRole(t *testing.T) {
	m := omp.Message{Role: omp.RoleTool, Content: "42", ToolCallID: "call_abc"}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal check: %v", err)
	}
	if got["role"] != "tool" {
		t.Errorf("role = %v, want %q", got["role"], "tool")
	}
	if got["tool_call_id"] != "call_abc" {
		t.Errorf("tool_call_id = %v, want %q", got["tool_call_id"], "call_abc")
	}
	if got["content"] != "42" {
		t.Errorf("content = %v, want %q", got["content"], "42")
	}
}

func TestMessageRoundTripWithToolCalls(t *testing.T) {
	original := omp.Message{
		Role: omp.RoleAssistant,
		ToolCalls: []omp.ToolCall{
			{ID: "call_1", Name: "search", Arguments: `{"q":"go"}`},
		},
	}
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded omp.Message
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(decoded.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(decoded.ToolCalls))
	}
	if decoded.ToolCalls[0].Name != "search" {
		t.Errorf("name = %q, want %q", decoded.ToolCalls[0].Name, "search")
	}
}

func TestRequestToolsSerialization(t *testing.T) {
	req := omp.Request{
		Model: "test",
		Messages: []omp.Message{
			{Role: omp.RoleUser, Content: "What is the weather?"},
		},
		Tools: []omp.Tool{
			{
				Name:        "get_weather",
				Description: "Get the current weather",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"city": map[string]any{"type": "string"},
					},
					"required": []any{"city"},
				},
			},
		},
		ToolChoice: &omp.ToolChoice{Mode: omp.ToolChoiceAuto},
	}
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded omp.Request
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(decoded.Tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(decoded.Tools))
	}
	if decoded.Tools[0].Name != "get_weather" {
		t.Errorf("name = %q, want %q", decoded.Tools[0].Name, "get_weather")
	}
	if decoded.ToolChoice.Mode != omp.ToolChoiceAuto {
		t.Errorf("tool_choice.mode = %q, want %q", decoded.ToolChoice.Mode, omp.ToolChoiceAuto)
	}
}

func TestProviderInterface(t *testing.T) {
	var p omp.Provider = &stubProvider{
		resp: &omp.Response{
			ID:    "test-id",
			Model: "test-model",
			Choices: []omp.Choice{
				{
					Message:      omp.Message{Role: omp.RoleAssistant, Content: "Hello!"},
					FinishReason: "stop",
				},
			},
		},
	}

	resp, err := p.Complete(context.Background(), omp.Request{
		Model: "test-model",
		Messages: []omp.Message{
			{Role: omp.RoleUser, Content: "Hi"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.ID != "test-id" {
		t.Errorf("expected ID %q, got %q", "test-id", resp.ID)
	}
	if len(resp.Choices) != 1 {
		t.Fatalf("expected 1 choice, got %d", len(resp.Choices))
	}
	if resp.Choices[0].Message.Content != "Hello!" {
		t.Errorf("expected content %q, got %q", "Hello!", resp.Choices[0].Message.Content)
	}
}

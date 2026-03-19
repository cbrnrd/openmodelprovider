package omp_test

import (
	"testing"

	"github.com/cbrnrd/openmodelprovider/pkg/omp"
)

func float64Ptr(v float64) *float64 { return &v }

func TestValidateEmptyMessages(t *testing.T) {
	req := omp.Request{Model: "m"}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for empty messages")
	}
}

func TestValidateInvalidRole(t *testing.T) {
	req := omp.Request{
		Model:    "m",
		Messages: []omp.Message{{Role: "invalid", Content: "x"}},
	}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for invalid role")
	}
}

func TestValidateToolMessageMissingToolCallID(t *testing.T) {
	req := omp.Request{
		Model: "m",
		Messages: []omp.Message{
			{Role: omp.RoleUser, Content: "hi"},
			{Role: omp.RoleTool, Content: "result"},
		},
	}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for tool message without tool_call_id")
	}
}

func TestValidateToolMessageWithToolCallID(t *testing.T) {
	req := omp.Request{
		Model: "m",
		Messages: []omp.Message{
			{Role: omp.RoleUser, Content: "hi"},
			{Role: omp.RoleTool, Content: "result", ToolCallID: "call_1"},
		},
	}
	if err := req.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateUserMessageEmptyContent(t *testing.T) {
	req := omp.Request{
		Model:    "m",
		Messages: []omp.Message{{Role: omp.RoleUser, Content: ""}},
	}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for empty user message content")
	}
}

func TestValidateUserMessageMultimodal(t *testing.T) {
	req := omp.Request{
		Model: "m",
		Messages: []omp.Message{
			{
				Role: omp.RoleUser,
				ContentParts: []omp.ContentPart{
					{Type: omp.ContentPartText, Text: "describe"},
					{Type: omp.ContentPartImageURL, ImageURL: &omp.ImageURL{URL: "https://example.com/img.png"}},
				},
			},
		},
	}
	if err := req.Validate(); err != nil {
		t.Fatalf("unexpected error for multimodal user message: %v", err)
	}
}

func TestValidateNegativeMaxTokens(t *testing.T) {
	req := omp.Request{
		Model:     "m",
		Messages:  []omp.Message{{Role: omp.RoleUser, Content: "hi"}},
		MaxTokens: -1,
	}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for negative max_tokens")
	}
}

func TestValidateTemperatureOutOfRange(t *testing.T) {
	tests := []struct {
		name string
		temp float64
		ok   bool
	}{
		{"negative", -0.1, false},
		{"too high", 2.5, false},
		{"zero", 0, true},
		{"max", 2.0, true},
		{"mid", 0.7, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := omp.Request{
				Model:       "m",
				Messages:    []omp.Message{{Role: omp.RoleUser, Content: "hi"}},
				Temperature: float64Ptr(tt.temp),
			}
			err := req.Validate()
			if tt.ok && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tt.ok && err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestValidateTopPOutOfRange(t *testing.T) {
	tests := []struct {
		name string
		topP float64
		ok   bool
	}{
		{"negative", -0.1, false},
		{"too high", 1.5, false},
		{"zero", 0, true},
		{"max", 1.0, true},
		{"mid", 0.9, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := omp.Request{
				Model:    "m",
				Messages: []omp.Message{{Role: omp.RoleUser, Content: "hi"}},
				TopP:     float64Ptr(tt.topP),
			}
			err := req.Validate()
			if tt.ok && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tt.ok && err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestValidateToolMissingName(t *testing.T) {
	req := omp.Request{
		Model:    "m",
		Messages: []omp.Message{{Role: omp.RoleUser, Content: "hi"}},
		Tools:    []omp.Tool{{Description: "no name"}},
	}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for tool without name")
	}
}

func TestValidateToolChoiceInvalidMode(t *testing.T) {
	req := omp.Request{
		Model:      "m",
		Messages:   []omp.Message{{Role: omp.RoleUser, Content: "hi"}},
		ToolChoice: &omp.ToolChoice{Mode: "invalid"},
	}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for invalid tool_choice mode")
	}
}

func TestValidateToolChoiceEmptyModeNoFunction(t *testing.T) {
	req := omp.Request{
		Model:      "m",
		Messages:   []omp.Message{{Role: omp.RoleUser, Content: "hi"}},
		ToolChoice: &omp.ToolChoice{},
	}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for empty tool_choice")
	}
}

func TestValidateToolChoiceValidModes(t *testing.T) {
	modes := []omp.ToolChoiceMode{omp.ToolChoiceAuto, omp.ToolChoiceNone, omp.ToolChoiceRequired}
	for _, mode := range modes {
		t.Run(string(mode), func(t *testing.T) {
			req := omp.Request{
				Model:      "m",
				Messages:   []omp.Message{{Role: omp.RoleUser, Content: "hi"}},
				ToolChoice: &omp.ToolChoice{Mode: mode},
			}
			if err := req.Validate(); err != nil {
				t.Fatalf("unexpected error for mode %q: %v", mode, err)
			}
		})
	}
}

func TestValidateToolChoiceForcedFunction(t *testing.T) {
	req := omp.Request{
		Model:    "m",
		Messages: []omp.Message{{Role: omp.RoleUser, Content: "hi"}},
		Tools:    []omp.Tool{{Name: "my_func"}},
		ToolChoice: &omp.ToolChoice{
			Function: "my_func",
		},
	}
	if err := req.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateValidRequest(t *testing.T) {
	req := omp.Request{
		Model: "gpt-4",
		Messages: []omp.Message{
			{Role: omp.RoleSystem, Content: "You are helpful."},
			{Role: omp.RoleUser, Content: "Hello"},
		},
		MaxTokens:   100,
		Temperature: float64Ptr(0.7),
		TopP:        float64Ptr(0.9),
		Tools: []omp.Tool{
			{Name: "get_weather", Description: "Get weather"},
		},
		ToolChoice: &omp.ToolChoice{Mode: omp.ToolChoiceAuto},
	}
	if err := req.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateAssistantEmptyContent(t *testing.T) {
	// Assistant messages with empty content are valid (e.g., tool call responses).
	req := omp.Request{
		Model: "m",
		Messages: []omp.Message{
			{Role: omp.RoleUser, Content: "hi"},
			{Role: omp.RoleAssistant, Content: "", ToolCalls: []omp.ToolCall{{ID: "c1", Name: "f"}}},
		},
	}
	if err := req.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateSystemEmptyContent(t *testing.T) {
	// System messages with empty content are technically valid.
	req := omp.Request{
		Model: "m",
		Messages: []omp.Message{
			{Role: omp.RoleSystem, Content: ""},
			{Role: omp.RoleUser, Content: "hi"},
		},
	}
	if err := req.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

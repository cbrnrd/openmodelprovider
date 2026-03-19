// Package anthropic provides an Anthropic Claude provider implementation.
package anthropic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"go.uber.org/zap"

	"github.com/cbrnrd/openmodelprovider/pkg/omp"
	"github.com/cbrnrd/openmodelprovider/pkg/omp/mediatype"
)

func init() {
	key := os.Getenv("ANTHROPIC_API_KEY")
	if key == "" {
		return
	}
	p, err := New(WithAPIKey(key))
	if err != nil {
		omp.Logger().Error("failed to initialize provider", zap.String("provider", "anthropic"), zap.Error(err))
		return
	}
	omp.Register("anthropic", p)
	omp.Logger().Info("registered provider", zap.String("provider", "anthropic"))
}

// Option configures the provider.
type Option func(*Provider)

// WithAPIKey sets the API key.
func WithAPIKey(key string) Option {
	return func(p *Provider) { p.apiKey = key }
}

// WithHTTPClient sets a custom HTTP client.
func WithHTTPClient(c *http.Client) Option {
	return func(p *Provider) { p.httpClient = c }
}

// Provider implements omp.Provider for the Anthropic Messages API.
type Provider struct {
	apiKey     string
	httpClient *http.Client
	client     *anthropic.Client
}

// New creates a new Anthropic provider with the given options.
func New(opts ...Option) (*Provider, error) {
	p := &Provider{}
	for _, o := range opts {
		o(p)
	}
	if p.apiKey == "" {
		return nil, fmt.Errorf("anthropic: API key is required")
	}

	sdkOpts := []option.RequestOption{
		option.WithAPIKey(p.apiKey),
	}
	if p.httpClient != nil {
		sdkOpts = append(sdkOpts, option.WithHTTPClient(p.httpClient))
	}
	client := anthropic.NewClient(sdkOpts...)
	p.client = &client

	return p, nil
}

// buildContentBlocks converts omp.ContentPart values to Anthropic content blocks.
func buildContentBlocks(parts []omp.ContentPart) []anthropic.ContentBlockParamUnion {
	blocks := make([]anthropic.ContentBlockParamUnion, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case omp.ContentPartText:
			blocks = append(blocks, anthropic.NewTextBlock(p.Text))
		case omp.ContentPartImageURL:
			if p.ImageURL == nil {
				continue
			}
			if mime, data, ok := mediatype.ParseDataURI(p.ImageURL.URL); ok {
				blocks = append(blocks, anthropic.NewImageBlockBase64(mime, data))
			} else {
				blocks = append(blocks, anthropic.NewImageBlock(anthropic.URLImageSourceParam{
					URL: p.ImageURL.URL,
				}))
			}
		}
	}
	return blocks
}

// buildTools converts omp.Tool values to Anthropic tool params.
func buildTools(tools []omp.Tool) []anthropic.ToolUnionParam {
	out := make([]anthropic.ToolUnionParam, 0, len(tools))
	for _, t := range tools {
		schema := anthropic.ToolInputSchemaParam{
			Properties: t.Parameters["properties"],
		}
		if req, ok := t.Parameters["required"].([]any); ok {
			for _, r := range req {
				if s, ok := r.(string); ok {
					schema.Required = append(schema.Required, s)
				}
			}
		}
		tp := anthropic.ToolUnionParamOfTool(schema, t.Name)
		if tp.OfTool != nil && t.Description != "" {
			tp.OfTool.Description = anthropic.String(t.Description)
		}
		out = append(out, tp)
	}
	return out
}

// buildParams maps an omp.Request to anthropic.MessageNewParams.
func buildParams(req omp.Request) anthropic.MessageNewParams {
	maxTokens := int64(req.MaxTokens)
	if maxTokens == 0 {
		maxTokens = 1024
	}

	var system []anthropic.TextBlockParam
	var messages []anthropic.MessageParam
	for _, m := range req.Messages {
		switch m.Role {
		case omp.RoleSystem:
			system = append(system, anthropic.TextBlockParam{Text: m.Content})
		case omp.RoleUser:
			if m.IsMultimodal() {
				messages = append(messages, anthropic.NewUserMessage(buildContentBlocks(m.ContentParts)...))
			} else {
				messages = append(messages, anthropic.NewUserMessage(anthropic.NewTextBlock(m.Content)))
			}
		case omp.RoleAssistant:
			if len(m.ToolCalls) > 0 {
				var blocks []anthropic.ContentBlockParamUnion
				if m.Content != "" {
					blocks = append(blocks, anthropic.NewTextBlock(m.Content))
				}
				for _, tc := range m.ToolCalls {
					var input any
					_ = json.Unmarshal([]byte(tc.Arguments), &input)
					blocks = append(blocks, anthropic.NewToolUseBlock(tc.ID, input, tc.Name))
				}
				messages = append(messages, anthropic.NewAssistantMessage(blocks...))
			} else {
				messages = append(messages, anthropic.NewAssistantMessage(anthropic.NewTextBlock(m.Content)))
			}
		case omp.RoleTool:
			messages = append(messages, anthropic.NewUserMessage(
				anthropic.NewToolResultBlock(m.ToolCallID, m.Content, false),
			))
		}
	}

	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(req.Model),
		MaxTokens: maxTokens,
		Messages:  messages,
	}
	if len(system) > 0 {
		params.System = system
	}
	if req.Temperature != nil {
		params.Temperature = anthropic.Float(float64(*req.Temperature))
	}
	if req.TopP != nil {
		params.TopP = anthropic.Float(float64(*req.TopP))
	}
	if len(req.Stop) > 0 {
		params.StopSequences = req.Stop
	}
	if len(req.Tools) > 0 {
		params.Tools = buildTools(req.Tools)
	}
	return params
}

// mapResponse converts an anthropic.Message to an omp.Response.
func mapResponse(msg *anthropic.Message) *omp.Response {
	var content strings.Builder
	var toolCalls []omp.ToolCall
	for _, block := range msg.Content {
		switch block.Type {
		case "text":
			content.WriteString(block.Text)
		case "tool_use":
			tu := block.AsToolUse()
			args, _ := json.Marshal(tu.Input)
			toolCalls = append(toolCalls, omp.ToolCall{
				ID:        tu.ID,
				Name:      tu.Name,
				Arguments: string(args),
			})
		}
	}

	finishReason := string(msg.StopReason)
	if finishReason == "tool_use" {
		finishReason = "tool_calls"
	}

	return &omp.Response{
		ID:    msg.ID,
		Model: string(msg.Model),
		Choices: []omp.Choice{
			{
				Message:      omp.Message{Role: omp.RoleAssistant, Content: content.String()},
				FinishReason: finishReason,
				ToolCalls:    toolCalls,
			},
		},
		Usage: omp.Usage{
			PromptTokens:     int(msg.Usage.InputTokens),
			CompletionTokens: int(msg.Usage.OutputTokens),
			TotalTokens:      int(msg.Usage.InputTokens + msg.Usage.OutputTokens),
		},
	}
}

// Complete sends a messages request to the Anthropic API and maps the response
// back to the unified omp.Response format.
func (p *Provider) Complete(ctx context.Context, req omp.Request) (*omp.Response, error) {
	msg, err := p.client.Messages.New(ctx, buildParams(req))
	if err != nil {
		return nil, fmt.Errorf("anthropic: %w", err)
	}
	return mapResponse(msg), nil
}

// CompleteStream sends a streaming messages request to the Anthropic API and
// returns a channel of StreamEvent values. The channel is closed when the
// stream ends.
func (p *Provider) CompleteStream(ctx context.Context, req omp.Request) (<-chan omp.StreamEvent, error) {
	stream := p.client.Messages.NewStreaming(ctx, buildParams(req))

	ch := make(chan omp.StreamEvent)
	go func() {
		defer close(ch)
		defer stream.Close()

		var msg anthropic.Message
		for stream.Next() {
			event := stream.Current()
			msg.Accumulate(event)

			if event.Type == "content_block_delta" && event.Delta.Type == "text_delta" && event.Delta.Text != "" {
				select {
				case ch <- omp.StreamEvent{Type: omp.EventTextDelta, Delta: event.Delta.Text}:
				case <-ctx.Done():
					return
				}
			}
		}
		if err := stream.Err(); err != nil {
			select {
			case ch <- omp.StreamEvent{Type: omp.EventError, Error: err.Error()}:
			case <-ctx.Done():
			}
			return
		}

		select {
		case ch <- omp.StreamEvent{Type: omp.EventCompleted, Response: mapResponse(&msg)}:
		case <-ctx.Done():
		}
	}()
	return ch, nil
}

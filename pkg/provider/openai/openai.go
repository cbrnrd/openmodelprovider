// Package openai provides an OpenAI (and OpenAI-compatible) provider implementation.
package openai

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"

	"go.uber.org/zap"

	"github.com/cbrnrd/openmodelprovider/pkg/omp"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/shared"
)

func init() {
	key := os.Getenv("OPENAI_API_KEY")
	if key == "" {
		return
	}
	p, err := New(WithAPIKey(key))
	if err != nil {
		omp.Logger().Error("failed to initialize provider", zap.String("provider", "openai"), zap.Error(err))
		return
	}
	omp.Register("openai", p)
	omp.Logger().Info("registered provider", zap.String("provider", "openai"))
}

// Option configures the provider.
type Option func(*options)

type options struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
}

// WithAPIKey sets the API key.
func WithAPIKey(key string) Option {
	return func(o *options) { o.apiKey = key }
}

// WithBaseURL sets a custom base URL (for OpenAI-compatible APIs).
func WithBaseURL(url string) Option {
	return func(o *options) { o.baseURL = url }
}

// WithHTTPClient sets a custom HTTP client.
func WithHTTPClient(c *http.Client) Option {
	return func(o *options) { o.httpClient = c }
}

// Provider implements omp.Provider for OpenAI and compatible APIs.
type Provider struct {
	client *openai.Client
}

// New creates a new OpenAI provider with the given options.
func New(opts ...Option) (*Provider, error) {
	o := &options{}
	for _, fn := range opts {
		fn(o)
	}
	if o.apiKey == "" {
		return nil, fmt.Errorf("openai: API key is required")
	}

	clientOpts := []option.RequestOption{
		option.WithAPIKey(o.apiKey),
	}
	if o.baseURL != "" {
		clientOpts = append(clientOpts, option.WithBaseURL(o.baseURL))
	}
	if o.httpClient != nil {
		clientOpts = append(clientOpts, option.WithHTTPClient(o.httpClient))
	}

	client := openai.NewClient(clientOpts...)
	return &Provider{client: &client}, nil
}

// buildMessages maps omp.Message values to OpenAI ChatCompletionMessageParamUnion values.
func buildMessages(msgs []omp.Message) []openai.ChatCompletionMessageParamUnion {
	out := make([]openai.ChatCompletionMessageParamUnion, 0, len(msgs))
	for _, m := range msgs {
		switch m.Role {
		case omp.RoleSystem:
			out = append(out, openai.SystemMessage(m.Content))
		case omp.RoleUser:
			if m.IsMultimodal() {
				out = append(out, openai.UserMessage(buildContentParts(m.ContentParts)))
			} else {
				out = append(out, openai.UserMessage(m.Content))
			}
		case omp.RoleAssistant:
			if len(m.ToolCalls) > 0 {
				var toolCalls []openai.ChatCompletionMessageToolCallUnionParam
				for _, tc := range m.ToolCalls {
					toolCalls = append(toolCalls, openai.ChatCompletionMessageToolCallUnionParam{
						OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
							ID: tc.ID,
							Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{
								Name:      tc.Name,
								Arguments: tc.Arguments,
							},
						},
					})
				}
				msg := openai.ChatCompletionAssistantMessageParam{
					Content: openai.ChatCompletionAssistantMessageParamContentUnion{
						OfString: openai.String(m.Content),
					},
					ToolCalls: toolCalls,
				}
				out = append(out, openai.ChatCompletionMessageParamUnion{OfAssistant: &msg})
			} else {
				out = append(out, openai.AssistantMessage(m.Content))
			}
		case omp.RoleTool:
			out = append(out, openai.ToolMessage(m.Content, m.ToolCallID))
		}
	}
	return out
}

// buildContentParts converts omp.ContentPart values to OpenAI content part unions.
func buildContentParts(parts []omp.ContentPart) []openai.ChatCompletionContentPartUnionParam {
	out := make([]openai.ChatCompletionContentPartUnionParam, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case omp.ContentPartText:
			out = append(out, openai.TextContentPart(p.Text))
		case omp.ContentPartImageURL:
			if p.ImageURL != nil {
				imgParam := openai.ChatCompletionContentPartImageImageURLParam{
					URL:    p.ImageURL.URL,
					Detail: p.ImageURL.Detail,
				}
				out = append(out, openai.ImageContentPart(imgParam))
			}
		}
	}
	return out
}

// buildTools converts omp.Tool values to OpenAI tool params.
func buildTools(tools []omp.Tool) []openai.ChatCompletionToolUnionParam {
	out := make([]openai.ChatCompletionToolUnionParam, 0, len(tools))
	for _, t := range tools {
		fn := shared.FunctionDefinitionParam{
			Name:        t.Name,
			Description: openai.String(t.Description),
			Parameters:  shared.FunctionParameters(t.Parameters),
		}
		if t.Strict {
			fn.Strict = openai.Bool(true)
		}
		out = append(out, openai.ChatCompletionFunctionTool(fn))
	}
	return out
}

// buildToolChoice maps an omp.ToolChoice to the OpenAI tool_choice param.
func buildToolChoice(tc *omp.ToolChoice) openai.ChatCompletionToolChoiceOptionUnionParam {
	if tc == nil {
		return openai.ChatCompletionToolChoiceOptionUnionParam{}
	}
	switch tc.Mode {
	case omp.ToolChoiceAuto:
		return openai.ChatCompletionToolChoiceOptionUnionParam{OfAuto: openai.String("auto")}
	case omp.ToolChoiceNone:
		return openai.ChatCompletionToolChoiceOptionUnionParam{OfAuto: openai.String("none")}
	case omp.ToolChoiceRequired:
		return openai.ChatCompletionToolChoiceOptionUnionParam{OfAuto: openai.String("required")}
	default:
		if tc.Function != "" {
			return openai.ToolChoiceOptionFunctionToolChoice(
				openai.ChatCompletionNamedToolChoiceFunctionParam{Name: tc.Function},
			)
		}
		return openai.ChatCompletionToolChoiceOptionUnionParam{}
	}
}

// buildParams constructs the ChatCompletionNewParams from an omp.Request.
func buildParams(req omp.Request) openai.ChatCompletionNewParams {
	params := openai.ChatCompletionNewParams{
		Model:    req.Model,
		Messages: buildMessages(req.Messages),
	}
	if req.MaxTokens > 0 {
		params.MaxCompletionTokens = openai.Int(int64(req.MaxTokens))
	}
	if req.Temperature != nil {
		params.Temperature = openai.Float(float64(*req.Temperature))
	}
	if req.TopP != nil {
		params.TopP = openai.Float(float64(*req.TopP))
	}
	if len(req.Stop) > 0 {
		params.Stop = openai.ChatCompletionNewParamsStopUnion{OfStringArray: req.Stop}
	}
	if len(req.Tools) > 0 {
		params.Tools = buildTools(req.Tools)
		params.ToolChoice = buildToolChoice(req.ToolChoice)
	}
	return params
}

// Complete sends a chat completion request to the OpenAI API.
func (p *Provider) Complete(ctx context.Context, req omp.Request) (*omp.Response, error) {
	completion, err := p.client.Chat.Completions.New(ctx, buildParams(req))
	if err != nil {
		return nil, fmt.Errorf("openai: %w", err)
	}

	resp := &omp.Response{
		ID:    completion.ID,
		Model: completion.Model,
		Usage: omp.Usage{
			PromptTokens:     int(completion.Usage.PromptTokens),
			CompletionTokens: int(completion.Usage.CompletionTokens),
			TotalTokens:      int(completion.Usage.TotalTokens),
		},
	}
	for _, c := range completion.Choices {
		choice := omp.Choice{
			Message:      omp.Message{Role: omp.RoleAssistant, Content: c.Message.Content},
			FinishReason: string(c.FinishReason),
		}
		for _, tc := range c.Message.ToolCalls {
			if tc.Type == "function" {
				fn := tc.AsFunction()
				choice.ToolCalls = append(choice.ToolCalls, omp.ToolCall{
					ID:        fn.ID,
					Name:      fn.Function.Name,
					Arguments: fn.Function.Arguments,
				})
			}
		}
		resp.Choices = append(resp.Choices, choice)
	}
	return resp, nil
}

// CompleteStream sends a streaming chat completion request and returns a
// channel of StreamEvent values. The channel is closed when the stream ends.
func (p *Provider) CompleteStream(ctx context.Context, req omp.Request) (<-chan omp.StreamEvent, error) {
	params := buildParams(req)
	params.StreamOptions = openai.ChatCompletionStreamOptionsParam{
		IncludeUsage: openai.Bool(true),
	}

	stream := p.client.Chat.Completions.NewStreaming(ctx, params)

	ch := make(chan omp.StreamEvent)
	go func() {
		defer close(ch)
		defer stream.Close()

		var fullContent strings.Builder
		var lastID, lastModel string
		var finishReason string
		var usage omp.Usage
		// Accumulate tool calls by index.
		toolCallMap := make(map[int64]*omp.ToolCall)

		for stream.Next() {
			chunk := stream.Current()
			if chunk.ID != "" {
				lastID = chunk.ID
			}
			if chunk.Model != "" {
				lastModel = chunk.Model
			}
			if chunk.Usage.PromptTokens != 0 || chunk.Usage.CompletionTokens != 0 {
				usage = omp.Usage{
					PromptTokens:     int(chunk.Usage.PromptTokens),
					CompletionTokens: int(chunk.Usage.CompletionTokens),
					TotalTokens:      int(chunk.Usage.TotalTokens),
				}
			}

			for _, c := range chunk.Choices {
				if string(c.FinishReason) != "" {
					finishReason = string(c.FinishReason)
				}
				if c.Delta.Content != "" {
					fullContent.WriteString(c.Delta.Content)
					select {
					case ch <- omp.StreamEvent{Type: omp.EventTextDelta, Delta: c.Delta.Content}:
					case <-ctx.Done():
						return
					}
				}
				for _, tc := range c.Delta.ToolCalls {
					existing, ok := toolCallMap[tc.Index]
					if !ok {
						existing = &omp.ToolCall{}
						toolCallMap[tc.Index] = existing
					}
					if tc.ID != "" {
						existing.ID = tc.ID
					}
					if tc.Function.Name != "" {
						existing.Name = tc.Function.Name
					}
					existing.Arguments += tc.Function.Arguments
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

		// Collect accumulated tool calls in order.
		var toolCalls []omp.ToolCall
		for i := int64(0); i < int64(len(toolCallMap)); i++ {
			if tc, ok := toolCallMap[i]; ok {
				toolCalls = append(toolCalls, *tc)
			}
		}

		ch <- omp.StreamEvent{
			Type: omp.EventCompleted,
			Response: &omp.Response{
				ID:    lastID,
				Model: lastModel,
				Choices: []omp.Choice{
					{
						Message:      omp.Message{Role: omp.RoleAssistant, Content: fullContent.String()},
						FinishReason: finishReason,
						ToolCalls:    toolCalls,
					},
				},
				Usage: usage,
			},
		}
	}()
	return ch, nil
}

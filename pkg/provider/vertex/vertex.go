// Package vertex provides a Google Cloud Vertex AI Gemini provider implementation.
package vertex

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"go.uber.org/zap"
	"google.golang.org/genai"

	"github.com/cbrnrd/openmodelprovider/pkg/omp"
	"github.com/cbrnrd/openmodelprovider/pkg/omp/mediatype"
)

func init() {
	project := os.Getenv("GOOGLE_CLOUD_PROJECT")
	location := os.Getenv("GOOGLE_CLOUD_LOCATION")
	if project == "" || location == "" {
		return
	}
	p, err := New(WithProject(project), WithLocation(location))
	if err != nil {
		omp.Logger().Error("failed to initialize provider", zap.String("provider", "vertex"), zap.Error(err))
		return
	}
	omp.Register("vertex", p)
	omp.Logger().Info("registered provider", zap.String("provider", "vertex"))
}

// Option configures the provider.
type Option func(*Provider)

// WithProject sets the GCP project ID.
func WithProject(project string) Option {
	return func(p *Provider) { p.project = project }
}

// WithLocation sets the GCP region (e.g. "us-central1").
func WithLocation(location string) Option {
	return func(p *Provider) { p.location = location }
}

// Provider implements omp.Provider and omp.StreamingProvider for the
// Vertex AI Gemini API using the official genai SDK.
type Provider struct {
	project  string
	location string
	client   *genai.Client
}

// New creates a new Vertex AI provider with the given options.
func New(opts ...Option) (*Provider, error) {
	p := &Provider{}
	for _, o := range opts {
		o(p)
	}
	if p.project == "" {
		return nil, fmt.Errorf("vertex: project ID is required")
	}
	if p.location == "" {
		return nil, fmt.Errorf("vertex: location is required")
	}

	ctx := context.Background()
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		Project:  p.project,
		Location: p.location,
		Backend:  genai.BackendVertexAI,
	})
	if err != nil {
		return nil, fmt.Errorf("vertex: create client: %w", err)
	}
	p.client = client

	return p, nil
}

// buildParts converts omp.ContentPart values to genai.Part values.
func buildParts(parts []omp.ContentPart) []*genai.Part {
	out := make([]*genai.Part, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case omp.ContentPartText:
			out = append(out, &genai.Part{Text: p.Text})
		case omp.ContentPartImageURL:
			if p.ImageURL == nil {
				continue
			}
			if mime, data, ok := mediatype.ParseDataURI(p.ImageURL.URL); ok {
				raw, err := base64.StdEncoding.DecodeString(data)
				if err != nil {
					continue
				}
				out = append(out, &genai.Part{
					InlineData: &genai.Blob{MIMEType: mime, Data: raw},
				})
			} else {
				out = append(out, &genai.Part{
					FileData: &genai.FileData{FileURI: p.ImageURL.URL},
				})
			}
		}
	}
	return out
}

// buildContents converts omp.Request messages into genai contents and a system instruction.
func buildContents(req omp.Request) ([]*genai.Content, *genai.Content) {
	var contents []*genai.Content
	var systemInstruction *genai.Content

	for _, m := range req.Messages {
		if m.Role == omp.RoleSystem {
			systemInstruction = &genai.Content{
				Parts: []*genai.Part{{Text: m.Content}},
			}
			continue
		}
		role := string(m.Role)
		if role == "assistant" {
			role = "model"
		}

		var parts []*genai.Part
		if m.IsMultimodal() {
			parts = buildParts(m.ContentParts)
		} else {
			parts = []*genai.Part{{Text: m.Content}}
		}
		contents = append(contents, &genai.Content{
			Role:  role,
			Parts: parts,
		})
	}

	return contents, systemInstruction
}

// buildConfig converts omp.Request fields into a genai.GenerateContentConfig.
func buildConfig(req omp.Request, systemInstruction *genai.Content) *genai.GenerateContentConfig {
	config := &genai.GenerateContentConfig{
		SystemInstruction: systemInstruction,
	}

	if req.Temperature != nil {
		config.Temperature = genai.Ptr(float32(*req.Temperature))
	}
	if req.TopP != nil {
		config.TopP = genai.Ptr(float32(*req.TopP))
	}
	if req.MaxTokens > 0 {
		config.MaxOutputTokens = int32(req.MaxTokens)
	}
	if len(req.Stop) > 0 {
		config.StopSequences = req.Stop
	}

	return config
}

// mapFinishReason maps a genai finish reason to the unified format.
func mapFinishReason(reason genai.FinishReason) string {
	switch reason {
	case genai.FinishReasonStop:
		return "stop"
	case genai.FinishReasonMaxTokens:
		return "length"
	case genai.FinishReasonSafety:
		return "content_filter"
	case genai.FinishReasonRecitation:
		return "content_filter"
	default:
		return strings.ToLower(string(reason))
	}
}

// mapUsage converts genai usage metadata to omp.Usage.
func mapUsage(u *genai.GenerateContentResponseUsageMetadata) omp.Usage {
	return omp.Usage{
		PromptTokens:     int(u.PromptTokenCount),
		CompletionTokens: int(u.CandidatesTokenCount),
		TotalTokens:      int(u.TotalTokenCount),
	}
}

// Complete sends a generateContent request to the Vertex AI API.
func (p *Provider) Complete(ctx context.Context, req omp.Request) (*omp.Response, error) {
	contents, systemInstruction := buildContents(req)
	config := buildConfig(req, systemInstruction)

	resp, err := p.client.Models.GenerateContent(ctx, req.Model, contents, config)
	if err != nil {
		return nil, fmt.Errorf("vertex: generate content: %w", err)
	}

	result := &omp.Response{
		Model: req.Model,
	}

	if len(resp.Candidates) > 0 {
		c := resp.Candidates[0]
		text := resp.Text()
		result.Choices = append(result.Choices, omp.Choice{
			Message:      omp.Message{Role: omp.RoleAssistant, Content: text},
			FinishReason: mapFinishReason(c.FinishReason),
		})
	}

	if resp.UsageMetadata != nil {
		result.Usage = mapUsage(resp.UsageMetadata)
	}

	return result, nil
}

// CompleteStream sends a streaming generateContent request and returns a channel
// of StreamEvent values. The channel is closed when the stream ends.
func (p *Provider) CompleteStream(ctx context.Context, req omp.Request) (<-chan omp.StreamEvent, error) {
	contents, systemInstruction := buildContents(req)
	config := buildConfig(req, systemInstruction)

	ch := make(chan omp.StreamEvent)
	go func() {
		defer close(ch)

		var fullContent strings.Builder
		var usage omp.Usage
		var finishReason string

		for resp, err := range p.client.Models.GenerateContentStream(ctx, req.Model, contents, config) {
			if err != nil {
				select {
				case ch <- omp.StreamEvent{Type: omp.EventError, Error: err.Error()}:
				case <-ctx.Done():
				}
				return
			}

			if resp.UsageMetadata != nil {
				usage = mapUsage(resp.UsageMetadata)
			}

			for _, c := range resp.Candidates {
				if c.FinishReason != "" {
					finishReason = mapFinishReason(c.FinishReason)
				}
				for _, part := range c.Content.Parts {
					if part.Text != "" {
						fullContent.WriteString(part.Text)
						select {
						case ch <- omp.StreamEvent{Type: omp.EventTextDelta, Delta: part.Text}:
						case <-ctx.Done():
							return
						}
					}
				}
			}
		}

		ch <- omp.StreamEvent{
			Type: omp.EventCompleted,
			Response: &omp.Response{
				Model: req.Model,
				Choices: []omp.Choice{
					{
						Message:      omp.Message{Role: omp.RoleAssistant, Content: fullContent.String()},
						FinishReason: finishReason,
					},
				},
				Usage: usage,
			},
		}
	}()
	return ch, nil
}

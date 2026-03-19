package api_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.uber.org/zap"

	"github.com/cbrnrd/openmodelprovider/pkg/api"
	"github.com/cbrnrd/openmodelprovider/pkg/auth"
	"github.com/cbrnrd/openmodelprovider/pkg/config"
	"github.com/cbrnrd/openmodelprovider/pkg/omp"
)

type stubProvider struct {
	resp *omp.Response
	err  error
}

func (s *stubProvider) Complete(_ context.Context, _ omp.Request) (*omp.Response, error) {
	return s.resp, s.err
}

type stubStreamProvider struct {
	stubProvider
	events []omp.StreamEvent
	err    error
}

func (s *stubStreamProvider) CompleteStream(_ context.Context, _ omp.Request) (<-chan omp.StreamEvent, error) {
	if s.err != nil {
		return nil, s.err
	}
	ch := make(chan omp.StreamEvent, len(s.events))
	for _, ev := range s.events {
		ch <- ev
	}
	close(ch)
	return ch, nil
}

type panicProvider struct{}

func (p *panicProvider) Complete(_ context.Context, _ omp.Request) (*omp.Response, error) {
	panic("unexpected failure")
}

func newTestServer() *api.Server {
	return api.New(zap.NewNop())
}

func TestHandleComplete(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{
			ID:    "resp-1",
			Model: "test-model",
			Choices: []omp.Choice{
				{Message: omp.Message{Role: omp.RoleAssistant, Content: "hi"}, FinishReason: "stop"},
			},
		},
	})

	body := `{"model":"test-model","messages":[{"role":"user","content":"hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "test")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp omp.Response
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.ID != "resp-1" {
		t.Errorf("expected ID %q, got %q", "resp-1", resp.ID)
	}
	if resp.Choices[0].Message.Content != "hi" {
		t.Errorf("expected content %q, got %q", "hi", resp.Choices[0].Message.Content)
	}
}

func TestHandleCompleteMultimodal(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{
			ID:    "resp-mm",
			Model: "test-model",
			Choices: []omp.Choice{
				{Message: omp.Message{Role: omp.RoleAssistant, Content: "I see a cat"}, FinishReason: "stop"},
			},
		},
	})

	body := `{
		"model": "test-model",
		"messages": [{
			"role": "user",
			"content": [
				{"type": "text", "text": "What is in this image?"},
				{"type": "image_url", "image_url": {"url": "https://example.com/cat.jpg"}}
			]
		}]
	}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "test")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp omp.Response
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.ID != "resp-mm" {
		t.Errorf("expected ID %q, got %q", "resp-mm", resp.ID)
	}
	if resp.Choices[0].Message.Content != "I see a cat" {
		t.Errorf("expected content %q, got %q", "I see a cat", resp.Choices[0].Message.Content)
	}
}

func TestHandleCompleteMissingHeader(t *testing.T) {
	srv := newTestServer()

	body := `{"model":"m","messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", w.Code)
	}
}

func TestHandleCompleteUnknownProvider(t *testing.T) {
	srv := newTestServer()

	body := `{"model":"m","messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "nope")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", w.Code)
	}
}

func TestHandleCompleteProviderError(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("fail", &stubProvider{err: fmt.Errorf("boom")})

	body := `{"model":"m","messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "fail")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadGateway {
		t.Fatalf("expected status 502, got %d", w.Code)
	}
}

func TestHandleListProviders(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("openai", &stubProvider{})
	srv.RegisterProvider("anthropic", &stubProvider{})

	req := httptest.NewRequest(http.MethodGet, "/v1/providers", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var result map[string][]string
	if err := json.NewDecoder(w.Body).Decode(&result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(result["providers"]) != 2 {
		t.Errorf("expected 2 providers, got %d", len(result["providers"]))
	}
}

func TestHandleStream(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubStreamProvider{
		events: []omp.StreamEvent{
			{Type: omp.EventTextDelta, Delta: "Hello"},
			{Type: omp.EventTextDelta, Delta: " world"},
			{Type: omp.EventCompleted, Response: &omp.Response{
				ID:    "resp-1",
				Model: "test-model",
				Choices: []omp.Choice{
					{Message: omp.Message{Role: omp.RoleAssistant, Content: "Hello world"}, FinishReason: "stop"},
				},
			}},
		},
	})

	body := `{"model":"test-model","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/stream", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "test")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("expected Content-Type text/event-stream, got %q", ct)
	}

	// Parse the SSE events from the response body.
	var events []omp.StreamEvent
	scanner := bufio.NewScanner(w.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		var ev omp.StreamEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			t.Fatalf("unmarshal event: %v", err)
		}
		events = append(events, ev)
	}

	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(events))
	}
	if events[0].Type != omp.EventTextDelta || events[0].Delta != "Hello" {
		t.Errorf("unexpected first event: %+v", events[0])
	}
	if events[1].Type != omp.EventTextDelta || events[1].Delta != " world" {
		t.Errorf("unexpected second event: %+v", events[1])
	}
	if events[2].Type != omp.EventCompleted {
		t.Errorf("expected completed event, got %+v", events[2])
	}
	if events[2].Response.Choices[0].Message.Content != "Hello world" {
		t.Errorf("unexpected final content: %q", events[2].Response.Choices[0].Message.Content)
	}
}

func TestHandleStreamNonStreamingProvider(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("basic", &stubProvider{})

	body := `{"model":"m","messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/stream", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "basic")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleStreamProviderError(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("fail", &stubStreamProvider{err: fmt.Errorf("stream boom")})

	body := `{"model":"m","messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/stream", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "fail")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadGateway {
		t.Fatalf("expected status 502, got %d: %s", w.Code, w.Body.String())
	}
}

// --- App-based route tests ---

func TestHandleAppComplete(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{
			ID:    "resp-1",
			Model: "test-model",
			Choices: []omp.Choice{
				{Message: omp.Message{Role: omp.RoleAssistant, Content: "hi"}, FinishReason: "stop"},
			},
		},
	})
	if err := srv.RegisterApp("fast", config.App{Provider: "test", Model: "test-model"}); err != nil {
		t.Fatalf("register app: %v", err)
	}

	// No model in body — the app provides it.
	body := `{"messages":[{"role":"user","content":"hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/fast/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp omp.Response
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Choices[0].Message.Content != "hi" {
		t.Errorf("expected content %q, got %q", "hi", resp.Choices[0].Message.Content)
	}
}

func TestHandleAppCompleteUnknown(t *testing.T) {
	srv := newTestServer()

	body := `{"messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/nope/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleAppStream(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubStreamProvider{
		events: []omp.StreamEvent{
			{Type: omp.EventTextDelta, Delta: "Hello"},
			{Type: omp.EventCompleted, Response: &omp.Response{
				ID:    "resp-1",
				Model: "test-model",
				Choices: []omp.Choice{
					{Message: omp.Message{Role: omp.RoleAssistant, Content: "Hello"}, FinishReason: "stop"},
				},
			}},
		},
	})
	if err := srv.RegisterApp("smart", config.App{Provider: "test", Model: "test-model"}); err != nil {
		t.Fatalf("register app: %v", err)
	}

	body := `{"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/smart/stream", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("expected Content-Type text/event-stream, got %q", ct)
	}

	var events []omp.StreamEvent
	scanner := bufio.NewScanner(w.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev omp.StreamEvent
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
			t.Fatalf("unmarshal event: %v", err)
		}
		events = append(events, ev)
	}

	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
}

func TestHandleListApps(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{})
	if err := srv.RegisterApp("fast", config.App{Provider: "test", Model: "gpt-4o-mini"}); err != nil {
		t.Fatalf("register app: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/apps", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var result struct {
		Apps map[string]struct {
			Provider string `json:"provider"`
			Model    string `json:"model"`
		} `json:"apps"`
	}
	if err := json.NewDecoder(w.Body).Decode(&result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(result.Apps) != 1 {
		t.Fatalf("expected 1 app, got %d", len(result.Apps))
	}
	if result.Apps["fast"].Model != "gpt-4o-mini" {
		t.Errorf("unexpected model: %s", result.Apps["fast"].Model)
	}
}

func TestHealthz(t *testing.T) {
	srv := newTestServer()

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/plain" {
		t.Errorf("expected Content-Type text/plain, got %q", ct)
	}
	if body := w.Body.String(); body != "." {
		t.Errorf("expected body %q, got %q", ".", body)
	}
}

func TestRegisterAppUnknownProvider(t *testing.T) {
	srv := newTestServer()
	err := srv.RegisterApp("bad", config.App{Provider: "nope", Model: "m"})
	if err == nil {
		t.Fatal("expected error for unknown provider")
	}
}

func TestAppFallbackComplete(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("failing", &stubProvider{err: fmt.Errorf("primary down")})
	srv.RegisterProvider("backup", &stubProvider{
		resp: &omp.Response{
			ID:    "fallback-resp",
			Model: "backup-model",
			Choices: []omp.Choice{
				{Message: omp.Message{Role: omp.RoleAssistant, Content: "from fallback"}, FinishReason: "stop"},
			},
		},
	})
	if err := srv.RegisterApp("resilient", config.App{
		Provider: "failing",
		Model:    "m",
		Fallbacks: []config.Fallback{
			{Provider: "backup", Model: "backup-model"},
		},
	}); err != nil {
		t.Fatalf("register app: %v", err)
	}

	body := `{"messages":[{"role":"user","content":"hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/resilient/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp omp.Response
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Choices[0].Message.Content != "from fallback" {
		t.Errorf("expected fallback content, got %q", resp.Choices[0].Message.Content)
	}
}

func TestAppFallbackStream(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("failing", &stubStreamProvider{err: fmt.Errorf("stream down")})
	srv.RegisterProvider("backup", &stubStreamProvider{
		events: []omp.StreamEvent{
			{Type: omp.EventTextDelta, Delta: "fallback"},
			{Type: omp.EventCompleted, Response: &omp.Response{
				ID:    "fb-1",
				Model: "backup-model",
				Choices: []omp.Choice{
					{Message: omp.Message{Role: omp.RoleAssistant, Content: "fallback"}, FinishReason: "stop"},
				},
			}},
		},
	})
	if err := srv.RegisterApp("resilient-stream", config.App{
		Provider: "failing",
		Model:    "m",
		Fallbacks: []config.Fallback{
			{Provider: "backup", Model: "backup-model"},
		},
	}); err != nil {
		t.Fatalf("register app: %v", err)
	}

	body := `{"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/resilient-stream/stream", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var events []omp.StreamEvent
	scanner := bufio.NewScanner(w.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev omp.StreamEvent
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
			t.Fatalf("unmarshal event: %v", err)
		}
		events = append(events, ev)
	}

	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[0].Delta != "fallback" {
		t.Errorf("expected fallback delta, got %q", events[0].Delta)
	}
}

func TestAppAllFallbacksFail(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("fail1", &stubProvider{err: fmt.Errorf("fail1")})
	srv.RegisterProvider("fail2", &stubProvider{err: fmt.Errorf("fail2")})
	if err := srv.RegisterApp("doomed", config.App{
		Provider: "fail1",
		Model:    "m",
		Fallbacks: []config.Fallback{
			{Provider: "fail2", Model: "m2"},
		},
	}); err != nil {
		t.Fatalf("register app: %v", err)
	}

	body := `{"messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/doomed/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", w.Code)
	}
}

func TestAppTimeout(t *testing.T) {
	slow := &stubProvider{
		resp: &omp.Response{ID: "slow"},
	}
	srv := newTestServer()
	srv.RegisterProvider("slow", slow)
	if err := srv.RegisterApp("timed", config.App{
		Provider: "slow",
		Model:    "m",
		Timeout:  "5ms",
	}); err != nil {
		t.Fatalf("register app: %v", err)
	}

	// This test verifies the timeout field is parsed correctly.
	// The stub responds instantly so it should succeed.
	body := `{"messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/timed/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

// --- Authorization tests ---

// injectIdentity returns middleware that sets an auth.Identity on the request context.
func injectIdentity(id *auth.Identity) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if id != nil {
				r = r.WithContext(auth.ContextWithIdentity(r.Context(), id))
			}
			next.ServeHTTP(w, r)
		})
	}
}

func TestAppAuthorizationAllowed(t *testing.T) {
	readerID := &auth.Identity{Subject: "reader-svc", Roles: []string{"reader"}}
	srv := api.New(zap.NewNop(), injectIdentity(readerID))
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{ID: "ok", Choices: []omp.Choice{{Message: omp.Message{Role: omp.RoleAssistant, Content: "hi"}}}},
	})
	if err := srv.RegisterApp("restricted", config.App{
		Provider:     "test",
		Model:        "m",
		AllowedRoles: []string{"reader"},
	}); err != nil {
		t.Fatal(err)
	}

	body := `{"messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/restricted/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAppAuthorizationDenied(t *testing.T) {
	writerID := &auth.Identity{Subject: "writer-svc", Roles: []string{"writer"}}
	srv := api.New(zap.NewNop(), injectIdentity(writerID))
	srv.RegisterProvider("test", &stubProvider{})
	if err := srv.RegisterApp("admin-only", config.App{
		Provider:     "test",
		Model:        "m",
		AllowedRoles: []string{"admin"},
	}); err != nil {
		t.Fatal(err)
	}

	body := `{"messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/admin-only/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAppAuthorizationAdminBypass(t *testing.T) {
	adminID := &auth.Identity{Subject: "admin-svc", Roles: []string{"admin"}}
	srv := api.New(zap.NewNop(), injectIdentity(adminID))
	srv.SetAdminRole("admin")
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{ID: "ok", Choices: []omp.Choice{{Message: omp.Message{Role: omp.RoleAssistant, Content: "hi"}}}},
	})
	if err := srv.RegisterApp("restricted", config.App{
		Provider:     "test",
		Model:        "m",
		AllowedRoles: []string{"reader"},
	}); err != nil {
		t.Fatal(err)
	}

	body := `{"messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/restricted/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 (admin bypass), got %d: %s", w.Code, w.Body.String())
	}
}

func TestAppAuthorizationUnauthenticated(t *testing.T) {
	srv := api.New(zap.NewNop()) // no identity middleware
	srv.RegisterProvider("test", &stubProvider{})
	if err := srv.RegisterApp("restricted", config.App{
		Provider:     "test",
		Model:        "m",
		AllowedRoles: []string{"reader"},
	}); err != nil {
		t.Fatal(err)
	}

	body := `{"messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/restricted/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthenticated, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAppAuthorizationNoRestrictions(t *testing.T) {
	srv := api.New(zap.NewNop()) // no identity
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{ID: "ok", Choices: []omp.Choice{{Message: omp.Message{Role: omp.RoleAssistant, Content: "hi"}}}},
	})
	if err := srv.RegisterApp("open", config.App{
		Provider: "test",
		Model:    "m",
		// no AllowedRoles — open to all
	}); err != nil {
		t.Fatal(err)
	}

	body := `{"messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/open/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for unrestricted app, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAppStreamAuthorizationDenied(t *testing.T) {
	writerID := &auth.Identity{Subject: "writer", Roles: []string{"writer"}}
	srv := api.New(zap.NewNop(), injectIdentity(writerID))
	srv.RegisterProvider("test", &stubStreamProvider{
		events: []omp.StreamEvent{{Type: omp.EventCompleted, Response: &omp.Response{ID: "x"}}},
	})
	if err := srv.RegisterApp("admin-only", config.App{
		Provider:     "test",
		Model:        "m",
		AllowedRoles: []string{"admin"},
	}); err != nil {
		t.Fatal(err)
	}

	body := `{"messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/admin-only/stream", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", w.Code, w.Body.String())
	}
}

func TestListAppsFiltersAuthorization(t *testing.T) {
	readerID := &auth.Identity{Subject: "reader-svc", Roles: []string{"reader"}}
	srv := api.New(zap.NewNop(), injectIdentity(readerID))
	srv.RegisterProvider("test", &stubProvider{})

	// One app the reader can see, one they can't.
	if err := srv.RegisterApp("public", config.App{Provider: "test", Model: "m"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.RegisterApp("internal", config.App{
		Provider:     "test",
		Model:        "m",
		AllowedRoles: []string{"admin"},
	}); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/apps", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var result struct {
		Apps map[string]any `json:"apps"`
	}
	if err := json.NewDecoder(w.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if _, ok := result.Apps["public"]; !ok {
		t.Error("expected public app to be visible")
	}
	if _, ok := result.Apps["internal"]; ok {
		t.Error("expected internal app to be hidden from reader")
	}
}

func TestGlobalAllowedRolesProviderRoute(t *testing.T) {
	readerID := &auth.Identity{Subject: "reader", Roles: []string{"reader"}}
	srv := api.New(zap.NewNop(), injectIdentity(readerID))
	srv.SetAllowedRoles([]string{"admin"})
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{ID: "ok", Choices: []omp.Choice{{Message: omp.Message{Role: omp.RoleAssistant, Content: "hi"}}}},
	})

	body := `{"model":"m","messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "test")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for reader on admin-only provider route, got %d", w.Code)
	}
}

func TestGlobalAllowedRolesProviderRouteAllowed(t *testing.T) {
	adminID := &auth.Identity{Subject: "admin", Roles: []string{"admin"}}
	srv := api.New(zap.NewNop(), injectIdentity(adminID))
	srv.SetAllowedRoles([]string{"admin"})
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{ID: "ok", Choices: []omp.Choice{{Message: omp.Message{Role: omp.RoleAssistant, Content: "hi"}}}},
	})

	body := `{"model":"m","messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "test")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin, got %d: %s", w.Code, w.Body.String())
	}
}

// --- Hot reload tests ---

func TestReloadAppsAddsAndRemovesApps(t *testing.T) {
	srv := newTestServer()
	stub := &stubProvider{
		resp: &omp.Response{ID: "ok", Choices: []omp.Choice{{Message: omp.Message{Role: omp.RoleAssistant, Content: "hi"}}}},
	}
	srv.RegisterProvider("test", stub)

	// Register initial app.
	if err := srv.RegisterApp("old-app", config.App{Provider: "test", Model: "m1"}); err != nil {
		t.Fatal(err)
	}

	// Reload with a different set of apps.
	err := srv.ReloadApps(&config.Config{
		Apps: map[string]config.App{
			"new-app": {Provider: "test", Model: "m2"},
		},
	})
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}

	// Old app should be gone.
	body := `{"messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/old-app/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for removed app, got %d", w.Code)
	}

	// New app should work.
	req = httptest.NewRequest(http.MethodPost, "/v1/apps/new-app/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for new app, got %d: %s", w.Code, w.Body.String())
	}
}

func TestReloadAppsUpdatesDefaults(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{ID: "ok", Choices: []omp.Choice{{Message: omp.Message{Role: omp.RoleAssistant, Content: "hi"}}}},
	})

	err := srv.ReloadApps(&config.Config{
		Defaults: &config.Defaults{Timeout: "5s", MaxRetries: 3},
		Apps: map[string]config.App{
			"app1": {Provider: "test", Model: "m"},
		},
	})
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}

	// Verify app works (inherits new defaults).
	body := `{"messages":[{"role":"user","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/app1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestReloadAppsRejectsUnknownProvider(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{})

	err := srv.ReloadApps(&config.Config{
		Apps: map[string]config.App{
			"bad": {Provider: "nonexistent", Model: "m"},
		},
	})
	if err == nil {
		t.Fatal("expected error for unknown provider")
	}
}

func TestReloadAppsRejectsInvalidTimeout(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{})

	err := srv.ReloadApps(&config.Config{
		Defaults: &config.Defaults{Timeout: "not-a-duration"},
		Apps:     map[string]config.App{},
	})
	if err == nil {
		t.Fatal("expected error for invalid default timeout")
	}
}

func TestHandleReloadEndpoint(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{ID: "ok", Choices: []omp.Choice{{Message: omp.Message{Role: omp.RoleAssistant, Content: "hi"}}}},
	})

	called := false
	srv.SetReloadFunc(func() error {
		called = true
		return nil
	})

	req := httptest.NewRequest(http.MethodPost, "/v1/admin/reload", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if !called {
		t.Error("expected reload function to be called")
	}
}

func TestHandleReloadEndpointNotConfigured(t *testing.T) {
	srv := newTestServer()

	req := httptest.NewRequest(http.MethodPost, "/v1/admin/reload", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleReloadEndpointError(t *testing.T) {
	srv := newTestServer()
	srv.SetReloadFunc(func() error {
		return fmt.Errorf("bad config")
	})

	req := httptest.NewRequest(http.MethodPost, "/v1/admin/reload", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleReloadEndpointAuthDenied(t *testing.T) {
	readerID := &auth.Identity{Subject: "reader", Roles: []string{"reader"}}
	srv := api.New(zap.NewNop(), injectIdentity(readerID))
	srv.SetAllowedRoles([]string{"admin"})
	srv.SetReloadFunc(func() error { return nil })

	req := httptest.NewRequest(http.MethodPost, "/v1/admin/reload", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", w.Code, w.Body.String())
	}
}

// --- Metrics tests ---

func TestMetricsEndpoint(t *testing.T) {
	srv := newTestServer()

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "omp_http_requests_total") {
		t.Error("expected omp_http_requests_total in metrics output")
	}
}

func TestMetricsRecordedOnRequest(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{
			ID:    "resp-1",
			Model: "test-model",
			Choices: []omp.Choice{
				{Message: omp.Message{Role: omp.RoleAssistant, Content: "hi"}, FinishReason: "stop"},
			},
			Usage: omp.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
		},
	})

	body := `{"model":"test-model","messages":[{"role":"user","content":"hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "test")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify metrics endpoint includes provider metrics.
	mReq := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	mW := httptest.NewRecorder()
	srv.ServeHTTP(mW, mReq)

	metricsBody := mW.Body.String()
	if !strings.Contains(metricsBody, "omp_provider_requests_total") {
		t.Error("expected omp_provider_requests_total in metrics output")
	}
	if !strings.Contains(metricsBody, "omp_provider_tokens_total") {
		t.Error("expected omp_provider_tokens_total in metrics output")
	}
}

// --- Tool calling tests ---

// --- Panic recovery tests ---

func TestPanicRecoveryReturns500(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("panic", &panicProvider{})

	body := `{"model":"m","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "panic")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 after panic, got %d: %s", w.Code, w.Body.String())
	}
}

// --- Readiness probe tests ---

func TestReadyzWithProviders(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{})

	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if body := w.Body.String(); body != "ok\n" {
		t.Errorf("expected body %q, got %q", "ok\n", body)
	}
}

func TestReadyzWithoutProviders(t *testing.T) {
	srv := newTestServer()

	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", w.Code, w.Body.String())
	}
}

// --- Request validation tests ---

func TestHandleCompleteValidationEmptyMessages(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{})

	body := `{"model":"m","messages":[]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "test")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleCompleteValidationInvalidRole(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{})

	body := `{"model":"m","messages":[{"role":"invalid","content":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "test")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleCompleteValidationBadTemperature(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{})

	body := `{"model":"m","messages":[{"role":"user","content":"hi"}],"temperature":5.0}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "test")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAppCompleteValidationRejectsInvalid(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{ID: "ok", Choices: []omp.Choice{{Message: omp.Message{Role: omp.RoleAssistant, Content: "hi"}}}},
	})
	if err := srv.RegisterApp("myapp", config.App{Provider: "test", Model: "m"}); err != nil {
		t.Fatal(err)
	}

	body := `{"messages":[]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/myapp/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestStreamValidationRejectsInvalid(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubStreamProvider{
		events: []omp.StreamEvent{{Type: omp.EventCompleted, Response: &omp.Response{ID: "x"}}},
	})

	body := `{"model":"m","messages":[]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/stream", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "test")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAppStreamValidationRejectsInvalid(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubStreamProvider{
		events: []omp.StreamEvent{{Type: omp.EventCompleted, Response: &omp.Response{ID: "x"}}},
	})
	if err := srv.RegisterApp("myapp", config.App{Provider: "test", Model: "m"}); err != nil {
		t.Fatal(err)
	}

	body := `{"messages":[]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/apps/myapp/stream", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

// --- Tool calling tests ---

func TestHandleCompleteWithToolCalls(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{
			ID:    "resp-tc",
			Model: "test-model",
			Choices: []omp.Choice{
				{
					Message:      omp.Message{Role: omp.RoleAssistant, Content: ""},
					FinishReason: "tool_calls",
					ToolCalls: []omp.ToolCall{
						{ID: "call_1", Name: "get_weather", Arguments: `{"city":"NYC"}`},
					},
				},
			},
		},
	})

	body := `{
		"model": "test-model",
		"messages": [{"role": "user", "content": "What is the weather in NYC?"}],
		"tools": [{"name": "get_weather", "description": "Get weather", "parameters": {"type": "object", "properties": {"city": {"type": "string"}}}}],
		"tool_choice": {"mode": "auto"}
	}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "test")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp omp.Response
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.ID != "resp-tc" {
		t.Errorf("expected ID %q, got %q", "resp-tc", resp.ID)
	}
	if len(resp.Choices) != 1 {
		t.Fatalf("expected 1 choice, got %d", len(resp.Choices))
	}
	if resp.Choices[0].FinishReason != "tool_calls" {
		t.Errorf("expected finish_reason %q, got %q", "tool_calls", resp.Choices[0].FinishReason)
	}
	if len(resp.Choices[0].ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(resp.Choices[0].ToolCalls))
	}
	tc := resp.Choices[0].ToolCalls[0]
	if tc.Name != "get_weather" {
		t.Errorf("expected tool name %q, got %q", "get_weather", tc.Name)
	}
	if tc.ID != "call_1" {
		t.Errorf("expected tool call ID %q, got %q", "call_1", tc.ID)
	}
}

func TestHandleCompleteToolResultRoundTrip(t *testing.T) {
	srv := newTestServer()
	srv.RegisterProvider("test", &stubProvider{
		resp: &omp.Response{
			ID:    "resp-final",
			Model: "test-model",
			Choices: []omp.Choice{
				{
					Message:      omp.Message{Role: omp.RoleAssistant, Content: "It is 72°F in NYC"},
					FinishReason: "stop",
				},
			},
		},
	})

	// Send a conversation with tool call + tool result in messages.
	body := `{
		"model": "test-model",
		"messages": [
			{"role": "user", "content": "What is the weather in NYC?"},
			{"role": "assistant", "content": "", "tool_calls": [{"id": "call_1", "name": "get_weather", "arguments": "{\"city\":\"NYC\"}"}]},
			{"role": "tool", "tool_call_id": "call_1", "content": "{\"temp\":72}"}
		]
	}`
	req := httptest.NewRequest(http.MethodPost, "/v1/complete", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderProvider, "test")

	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp omp.Response
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Choices[0].Message.Content != "It is 72°F in NYC" {
		t.Errorf("expected final content, got %q", resp.Choices[0].Message.Content)
	}
}

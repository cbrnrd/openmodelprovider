// Package api provides an HTTP handler that routes completion requests
// to the appropriate LLM provider based on a request header or app slug.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime/debug"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"

	"github.com/cbrnrd/openmodelprovider/pkg/auth"
	"github.com/cbrnrd/openmodelprovider/pkg/config"
	"github.com/cbrnrd/openmodelprovider/pkg/metrics"
	"github.com/cbrnrd/openmodelprovider/pkg/omp"
)

// HeaderProvider is the HTTP header used to select the LLM provider.
const HeaderProvider = "X-Model-Provider"

// appFallback is an alternative provider+model for an app.
type appFallback struct {
	provider omp.Provider
	model    string
}

// app is a resolved application binding: a provider instance + model name,
// with optional timeout, retry, fallback, and authorization configuration.
type app struct {
	provider     omp.Provider
	model        string
	timeout      time.Duration
	maxRetries   int
	fallbacks    []appFallback
	allowedRoles []string
}

// Server is the HTTP API server that dispatches requests to registered providers.
type Server struct {
	mu             sync.RWMutex
	providers      map[string]omp.Provider
	apps           map[string]app
	router         chi.Router
	logger         *zap.Logger
	defaultTimeout time.Duration
	defaultRetries int
	adminRole      string
	allowedRoles   []string // global role restriction for header-based routes
	reloadFunc     func() error
}

// New creates a new Server and registers its routes. Optional middleware
// functions are installed after the built-in middleware but before routes,
// which is required by chi.
func New(logger *zap.Logger, middlewares ...func(http.Handler) http.Handler) *Server {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Heartbeat("/healthz"))

	s := &Server{
		providers: make(map[string]omp.Provider),
		apps:      make(map[string]app),
		router:    r,
		logger:    logger,
	}

	r.Use(s.recoverer)
	r.Use(s.requestLogger)
	r.Use(s.metricsMiddleware)

	for _, mw := range middlewares {
		r.Use(mw)
	}

	// Direct provider routes (header-based).
	r.Post("/v1/complete", s.handleComplete)
	r.Post("/v1/stream", s.handleStream)
	r.Get("/v1/providers", s.handleListProviders)

	// App-based routes (slug in URL).
	r.Post("/v1/apps/{app}/complete", s.handleAppComplete)
	r.Post("/v1/apps/{app}/stream", s.handleAppStream)
	r.Get("/v1/apps", s.handleListApps)

	// Admin routes.
	r.Post("/v1/admin/reload", s.handleReload)

	// Readiness probe.
	r.Get("/readyz", s.handleReadyz)

	// Metrics endpoint.
	r.Handle("/metrics", promhttp.Handler())

	return s
}

// RegisterProvider adds a named provider that can be selected via the
// X-Model-Provider header.
func (s *Server) RegisterProvider(name string, p omp.Provider) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.providers[name] = p
}

// SetDefaults configures the default timeout and retry count for requests
// that don't have per-app settings (including header-based routes).
func (s *Server) SetDefaults(timeout time.Duration, maxRetries int) {
	s.defaultTimeout = timeout
	s.defaultRetries = maxRetries
}

// SetAdminRole configures a role that bypasses per-app authorization checks.
func (s *Server) SetAdminRole(role string) {
	s.adminRole = role
}

// SetAllowedRoles configures global role restrictions for header-based
// (non-app) routes. When set, only identities with at least one of the
// listed roles (or the admin role) can access /v1/complete and /v1/stream.
func (s *Server) SetAllowedRoles(roles []string) {
	s.allowedRoles = roles
}

// SetReloadFunc registers a callback invoked by the POST /v1/admin/reload
// endpoint. The callback should re-read the config file and call
// Server.ReloadApps.
func (s *Server) SetReloadFunc(fn func() error) {
	s.reloadFunc = fn
}

// RegisterApp registers a named application that maps to a provider and model.
// The provider must already be registered.
func (s *Server) RegisterApp(name string, cfg config.App) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.providers[cfg.Provider]
	if !ok {
		return fmt.Errorf("app %q references unknown provider %q", name, cfg.Provider)
	}

	a := app{
		provider:     p,
		model:        cfg.Model,
		timeout:      s.defaultTimeout,
		maxRetries:   s.defaultRetries,
		allowedRoles: cfg.AllowedRoles,
	}

	if cfg.Timeout != "" {
		d, err := time.ParseDuration(cfg.Timeout)
		if err != nil {
			return fmt.Errorf("app %q: invalid timeout %q: %w", name, cfg.Timeout, err)
		}
		a.timeout = d
	}
	if cfg.MaxRetries > 0 {
		a.maxRetries = cfg.MaxRetries
	}

	for _, fb := range cfg.Fallbacks {
		fp, ok := s.providers[fb.Provider]
		if !ok {
			return fmt.Errorf("app %q fallback references unknown provider %q", name, fb.Provider)
		}
		a.fallbacks = append(a.fallbacks, appFallback{provider: fp, model: fb.Model})
	}

	s.apps[name] = a
	return nil
}

// ReloadApps replaces all registered apps and default settings from the
// given config. Providers are not reloaded (they are initialized from
// environment variables at startup). This method is safe for concurrent use.
func (s *Server) ReloadApps(cfg *config.Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Update defaults.
	if cfg.Defaults != nil {
		if cfg.Defaults.Timeout != "" {
			d, err := time.ParseDuration(cfg.Defaults.Timeout)
			if err != nil {
				return fmt.Errorf("reload: invalid default timeout %q: %w", cfg.Defaults.Timeout, err)
			}
			s.defaultTimeout = d
		} else {
			s.defaultTimeout = 0
		}
		s.defaultRetries = cfg.Defaults.MaxRetries
	}

	// Update authorization settings.
	if cfg.Auth != nil {
		s.adminRole = cfg.Auth.AdminRole
		s.allowedRoles = cfg.Auth.AllowedRoles
	}

	// Rebuild apps map.
	newApps := make(map[string]app, len(cfg.Apps))
	for name, appCfg := range cfg.Apps {
		p, ok := s.providers[appCfg.Provider]
		if !ok {
			return fmt.Errorf("reload: app %q references unknown provider %q", name, appCfg.Provider)
		}

		a := app{
			provider:     p,
			model:        appCfg.Model,
			timeout:      s.defaultTimeout,
			maxRetries:   s.defaultRetries,
			allowedRoles: appCfg.AllowedRoles,
		}

		if appCfg.Timeout != "" {
			d, err := time.ParseDuration(appCfg.Timeout)
			if err != nil {
				return fmt.Errorf("reload: app %q: invalid timeout %q: %w", name, appCfg.Timeout, err)
			}
			a.timeout = d
		}
		if appCfg.MaxRetries > 0 {
			a.maxRetries = appCfg.MaxRetries
		}

		for _, fb := range appCfg.Fallbacks {
			fp, ok := s.providers[fb.Provider]
			if !ok {
				return fmt.Errorf("reload: app %q fallback references unknown provider %q", name, fb.Provider)
			}
			a.fallbacks = append(a.fallbacks, appFallback{provider: fp, model: fb.Model})
		}

		newApps[name] = a
	}

	s.apps = newApps
	return nil
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.router.ServeHTTP(w, r)
}

func (s *Server) handleComplete(w http.ResponseWriter, r *http.Request) {
	if !s.checkProviderAccess(w, r) {
		return
	}

	providerName := r.Header.Get(HeaderProvider)
	if providerName == "" {
		writeError(w, http.StatusBadRequest, "missing required header: "+HeaderProvider)
		return
	}

	s.mu.RLock()
	p, ok := s.providers[providerName]
	s.mu.RUnlock()
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown provider: %q", providerName))
		return
	}

	var req omp.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}

	ctx := r.Context()
	if s.defaultTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.defaultTimeout)
		defer cancel()
	}

	start := time.Now()
	resp, err := omp.CompleteWithRetry(ctx, p, req, s.defaultRetries)
	duration := time.Since(start).Seconds()
	if err != nil {
		metrics.ProviderRequestsTotal.WithLabelValues(providerName, req.Model, "", "complete", "error").Inc()
		metrics.ProviderRequestDuration.WithLabelValues(providerName, req.Model, "", "complete").Observe(duration)
		s.logger.Error("provider complete failed", zap.String("provider", providerName), zap.Error(err))
		writeError(w, http.StatusBadGateway, "provider error: "+err.Error())
		return
	}

	metrics.ProviderRequestsTotal.WithLabelValues(providerName, req.Model, "", "complete", "ok").Inc()
	metrics.ProviderRequestDuration.WithLabelValues(providerName, req.Model, "", "complete").Observe(duration)
	metrics.RecordTokens(providerName, req.Model, "", resp.Usage.PromptTokens, resp.Usage.CompletionTokens)

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	if !s.checkProviderAccess(w, r) {
		return
	}

	providerName := r.Header.Get(HeaderProvider)
	if providerName == "" {
		writeError(w, http.StatusBadRequest, "missing required header: "+HeaderProvider)
		return
	}

	s.mu.RLock()
	p, ok := s.providers[providerName]
	s.mu.RUnlock()
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown provider: %q", providerName))
		return
	}

	sp, ok := p.(omp.StreamingProvider)
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("provider %q does not support streaming", providerName))
		return
	}

	var req omp.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}

	ctx := r.Context()
	if s.defaultTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.defaultTimeout)
		defer cancel()
	}

	start := time.Now()
	ch, err := omp.StreamWithRetry(ctx, sp, req, s.defaultRetries)
	duration := time.Since(start).Seconds()
	if err != nil {
		metrics.ProviderRequestsTotal.WithLabelValues(providerName, req.Model, "", "stream", "error").Inc()
		metrics.ProviderRequestDuration.WithLabelValues(providerName, req.Model, "", "stream").Observe(duration)
		s.logger.Error("provider stream failed", zap.String("provider", providerName), zap.Error(err))
		writeError(w, http.StatusBadGateway, "provider error: "+err.Error())
		return
	}

	metrics.ProviderRequestsTotal.WithLabelValues(providerName, req.Model, "", "stream", "ok").Inc()
	metrics.ProviderRequestDuration.WithLabelValues(providerName, req.Model, "", "stream").Observe(duration)

	writeSSE(w, ch)
}

func (s *Server) handleListProviders(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	names := make([]string, 0, len(s.providers))
	for name := range s.providers {
		names = append(names, name)
	}
	s.mu.RUnlock()

	sort.Strings(names)
	writeJSON(w, http.StatusOK, map[string][]string{"providers": names})
}

// resolveApp looks up the app from the URL slug and checks authorization.
func (s *Server) resolveApp(w http.ResponseWriter, r *http.Request) (app, bool) {
	name := chi.URLParam(r, "app")
	s.mu.RLock()
	a, ok := s.apps[name]
	s.mu.RUnlock()
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown app: %q", name))
		return app{}, false
	}

	if len(a.allowedRoles) > 0 {
		id := auth.IdentityFromContext(r.Context())
		if !auth.Authorize(id, a.allowedRoles, s.adminRole) {
			metrics.AuthFailuresTotal.WithLabelValues("app_forbidden").Inc()
			s.logger.Warn("authorization denied",
				zap.String("app", name),
				zap.String("subject", identitySubject(id)),
			)
			writeError(w, http.StatusForbidden, fmt.Sprintf("access denied for app %q", name))
			return app{}, false
		}
	}

	return a, true
}

// checkProviderAccess verifies the caller is authorized for header-based routes.
func (s *Server) checkProviderAccess(w http.ResponseWriter, r *http.Request) bool {
	if len(s.allowedRoles) == 0 {
		return true
	}
	id := auth.IdentityFromContext(r.Context())
	if auth.Authorize(id, s.allowedRoles, s.adminRole) {
		return true
	}
	metrics.AuthFailuresTotal.WithLabelValues("provider_forbidden").Inc()
	s.logger.Warn("authorization denied for provider route",
		zap.String("subject", identitySubject(id)),
		zap.String("path", r.URL.Path),
	)
	writeError(w, http.StatusForbidden, "access denied")
	return false
}

func identitySubject(id *auth.Identity) string {
	if id == nil {
		return ""
	}
	return id.Subject
}

// providerNameOf returns the registered name for a provider instance.
// Must be called with s.mu held (at least RLock).
func (s *Server) providerNameOf(p omp.Provider) string {
	for name, rp := range s.providers {
		if rp == p {
			return name
		}
	}
	return "unknown"
}

func (s *Server) handleAppComplete(w http.ResponseWriter, r *http.Request) {
	a, ok := s.resolveApp(w, r)
	if !ok {
		return
	}

	var req omp.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}

	ctx := r.Context()
	if a.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, a.timeout)
		defer cancel()
	}

	appName := chi.URLParam(r, "app")

	s.mu.RLock()
	provName := s.providerNameOf(a.provider)
	s.mu.RUnlock()

	// Try primary provider with retries.
	req.Model = a.model
	start := time.Now()
	resp, err := omp.CompleteWithRetry(ctx, a.provider, req, a.maxRetries)

	// On failure, try each fallback provider.
	if err != nil {
		metrics.ProviderRequestsTotal.WithLabelValues(provName, a.model, appName, "complete", "error").Inc()
		for _, fb := range a.fallbacks {
			metrics.ProviderFallbacksTotal.WithLabelValues(appName).Inc()
			s.logger.Warn("primary provider failed, trying fallback",
				zap.String("app", appName), zap.Error(err))
			s.mu.RLock()
			fbProvName := s.providerNameOf(fb.provider)
			s.mu.RUnlock()
			req.Model = fb.model
			resp, err = omp.CompleteWithRetry(ctx, fb.provider, req, a.maxRetries)
			if err == nil {
				provName = fbProvName
				break
			}
			metrics.ProviderRequestsTotal.WithLabelValues(fbProvName, fb.model, appName, "complete", "error").Inc()
		}
	}

	duration := time.Since(start).Seconds()
	if err != nil {
		metrics.ProviderRequestDuration.WithLabelValues(provName, req.Model, appName, "complete").Observe(duration)
		s.logger.Error("app complete failed", zap.String("app", appName), zap.Error(err))
		writeError(w, http.StatusBadGateway, "provider error: "+err.Error())
		return
	}

	metrics.ProviderRequestsTotal.WithLabelValues(provName, req.Model, appName, "complete", "ok").Inc()
	metrics.ProviderRequestDuration.WithLabelValues(provName, req.Model, appName, "complete").Observe(duration)
	metrics.RecordTokens(provName, req.Model, appName, resp.Usage.PromptTokens, resp.Usage.CompletionTokens)

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAppStream(w http.ResponseWriter, r *http.Request) {
	a, ok := s.resolveApp(w, r)
	if !ok {
		return
	}

	var req omp.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}

	ctx := r.Context()
	if a.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, a.timeout)
		defer cancel()
	}

	appName := chi.URLParam(r, "app")

	s.mu.RLock()
	provName := s.providerNameOf(a.provider)
	s.mu.RUnlock()

	// Try primary provider with retries.
	req.Model = a.model
	sp, isStreaming := a.provider.(omp.StreamingProvider)
	if !isStreaming {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("app %q does not support streaming", appName))
		return
	}

	start := time.Now()
	ch, err := omp.StreamWithRetry(ctx, sp, req, a.maxRetries)

	// On failure, try each fallback provider that supports streaming.
	if err != nil {
		metrics.ProviderRequestsTotal.WithLabelValues(provName, a.model, appName, "stream", "error").Inc()
		for _, fb := range a.fallbacks {
			fbSP, ok := fb.provider.(omp.StreamingProvider)
			if !ok {
				continue
			}
			metrics.ProviderFallbacksTotal.WithLabelValues(appName).Inc()
			s.logger.Warn("primary provider failed, trying fallback",
				zap.String("app", appName), zap.Error(err))
			s.mu.RLock()
			fbProvName := s.providerNameOf(fb.provider)
			s.mu.RUnlock()
			req.Model = fb.model
			ch, err = omp.StreamWithRetry(ctx, fbSP, req, a.maxRetries)
			if err == nil {
				provName = fbProvName
				break
			}
			metrics.ProviderRequestsTotal.WithLabelValues(fbProvName, fb.model, appName, "stream", "error").Inc()
		}
	}

	duration := time.Since(start).Seconds()
	if err != nil {
		metrics.ProviderRequestDuration.WithLabelValues(provName, req.Model, appName, "stream").Observe(duration)
		s.logger.Error("app stream failed", zap.String("app", appName), zap.Error(err))
		writeError(w, http.StatusBadGateway, "provider error: "+err.Error())
		return
	}

	metrics.ProviderRequestsTotal.WithLabelValues(provName, req.Model, appName, "stream", "ok").Inc()
	metrics.ProviderRequestDuration.WithLabelValues(provName, req.Model, appName, "stream").Observe(duration)

	writeSSE(w, ch)
}

// appInfo is the JSON representation of a registered app.
type appInfo struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

func (s *Server) handleListApps(w http.ResponseWriter, r *http.Request) {
	id := auth.IdentityFromContext(r.Context())

	s.mu.RLock()
	result := make(map[string]appInfo, len(s.apps))
	// We need provider name, but app only stores the provider instance.
	// Build a reverse lookup.
	providerNames := make(map[omp.Provider]string, len(s.providers))
	for name, p := range s.providers {
		providerNames[p] = name
	}
	for name, a := range s.apps {
		if !auth.Authorize(id, a.allowedRoles, s.adminRole) {
			continue
		}
		result[name] = appInfo{
			Provider: providerNames[a.provider],
			Model:    a.model,
		}
	}
	s.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{"apps": result})
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	if !s.checkProviderAccess(w, r) {
		return
	}

	if s.reloadFunc == nil {
		writeError(w, http.StatusServiceUnavailable, "reload not configured")
		return
	}

	if err := s.reloadFunc(); err != nil {
		s.logger.Error("config reload failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "reload failed: "+err.Error())
		return
	}

	s.logger.Info("config reloaded via admin endpoint")
	writeJSON(w, http.StatusOK, map[string]string{"status": "reloaded"})
}

// recoverer is a middleware that recovers from panics, logs the error and
// stack trace with zap, and returns a 500 response.
func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rv := recover(); rv != nil {
				if rv == http.ErrAbortHandler {
					panic(rv)
				}
				s.logger.Error("panic recovered",
					zap.Any("panic", rv),
					zap.String("method", r.Method),
					zap.String("path", r.URL.Path),
					zap.String("request_id", middleware.GetReqID(r.Context())),
					zap.String("stack", string(debug.Stack())),
				)
				if r.Header.Get("Connection") != "Upgrade" {
					w.WriteHeader(http.StatusInternalServerError)
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// handleReadyz reports whether the server is ready to handle requests.
// It checks that at least one provider is registered.
func (s *Server) handleReadyz(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	n := len(s.providers)
	s.mu.RUnlock()

	if n == 0 {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("not ready: no providers registered\n"))
		return
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

// metricsMiddleware records HTTP request count and latency.
func (s *Server) metricsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

		next.ServeHTTP(ww, r)

		// Use the chi route pattern for the label to avoid cardinality explosion.
		route := chi.RouteContext(r.Context()).RoutePattern()
		if route == "" {
			route = "unknown"
		}
		status := strconv.Itoa(ww.Status())
		metrics.HTTPRequestsTotal.WithLabelValues(r.Method, route, status).Inc()
		metrics.HTTPRequestDuration.WithLabelValues(r.Method, route).Observe(time.Since(start).Seconds())
	})
}

// requestLogger is a middleware that logs every request using structured zap fields.
// It wraps the response writer to capture the status code.
func (s *Server) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

		next.ServeHTTP(ww, r)

		fields := []zap.Field{
			zap.String("method", r.Method),
			zap.String("path", r.URL.Path),
			zap.Int("status", ww.Status()),
			zap.Int("bytes", ww.BytesWritten()),
			zap.Duration("duration", time.Since(start)),
			zap.String("request_id", middleware.GetReqID(r.Context())),
			zap.String("remote_addr", r.RemoteAddr),
		}
		if appName := chi.URLParam(r, "app"); appName != "" {
			fields = append(fields, zap.String("app", appName))
		}
		if id := auth.IdentityFromContext(r.Context()); id != nil {
			fields = append(fields, zap.String("subject", id.Subject), zap.String("auth_method", id.Method))
		}
		s.logger.Info("http request", fields...)
	})
}

// errorResponse is the JSON body returned for errors.
type errorResponse struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorResponse{Error: msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeSSE(w http.ResponseWriter, ch <-chan omp.StreamEvent) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming not supported by server")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	enc := json.NewEncoder(w)
	for ev := range ch {
		fmt.Fprintf(w, "data: ")
		_ = enc.Encode(ev)
		fmt.Fprintf(w, "\n")
		flusher.Flush()
	}
}

package auth

import (
	"encoding/json"
	"net/http"

	"go.uber.org/zap"

	"github.com/cbrnrd/openmodelprovider/pkg/metrics"
)

// Middleware is an HTTP middleware that authenticates requests using
// the configured authenticators and enforces usage limits.
type Middleware struct {
	authenticators []Authenticator
	usage          *UsageTracker
	required       bool
	logger         *zap.Logger
}

// MiddlewareOption configures the auth middleware.
type MiddlewareOption func(*Middleware)

// WithRequired sets whether authentication is required.
func WithRequired(required bool) MiddlewareOption {
	return func(m *Middleware) { m.required = required }
}

// NewMiddleware creates an auth middleware that tries each authenticator
// in order and enforces usage limits on authenticated identities.
func NewMiddleware(logger *zap.Logger, authenticators []Authenticator, opts ...MiddlewareOption) *Middleware {
	m := &Middleware{
		authenticators: authenticators,
		usage:          NewUsageTracker(),
		logger:         logger,
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// Handler returns the chi-compatible middleware handler.
func (m *Middleware) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var identity *Identity
		for _, auth := range m.authenticators {
			id, err := auth.Authenticate(r)
			if err != nil {
				metrics.AuthFailuresTotal.WithLabelValues("invalid_credentials").Inc()
				m.logger.Warn("authentication failed",
					zap.String("method", r.Method),
					zap.String("path", r.URL.Path),
					zap.Error(err),
				)
				writeAuthError(w, http.StatusUnauthorized, "invalid credentials")
				return
			}
			if id != nil {
				identity = id
				break
			}
		}

		if identity == nil && m.required {
			metrics.AuthFailuresTotal.WithLabelValues("unauthenticated").Inc()
			writeAuthError(w, http.StatusUnauthorized, "authentication required")
			return
		}

		if identity != nil {
			if identity.Limits != nil && !m.usage.Allow(identity.Subject, identity.Limits) {
				metrics.AuthFailuresTotal.WithLabelValues("rate_limited").Inc()
				m.logger.Warn("rate limit exceeded",
					zap.String("subject", identity.Subject),
					zap.String("method", r.Method),
					zap.String("path", r.URL.Path),
				)
				writeAuthError(w, http.StatusTooManyRequests, "rate limit exceeded")
				return
			}
			r = r.WithContext(ContextWithIdentity(r.Context(), identity))
		}

		next.ServeHTTP(w, r)
	})
}

func writeAuthError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

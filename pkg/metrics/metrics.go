// Package metrics provides Prometheus metrics for the openmodelprovider service.
package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

const namespace = "omp"

// HTTP request metrics.
var (
	// HTTPRequestsTotal counts HTTP requests by method, path pattern, and status code.
	HTTPRequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "http_requests_total",
		Help:      "Total number of HTTP requests.",
	}, []string{"method", "route", "status"})

	// HTTPRequestDuration observes HTTP request latency by method and path pattern.
	HTTPRequestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace,
		Name:      "http_request_duration_seconds",
		Help:      "HTTP request latency in seconds.",
		Buckets:   []float64{.01, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60},
	}, []string{"method", "route"})
)

// Provider request metrics.
var (
	// ProviderRequestsTotal counts provider calls by provider, model, app, mode, and outcome.
	ProviderRequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "provider_requests_total",
		Help:      "Total number of provider requests.",
	}, []string{"provider", "model", "app", "mode", "status"})

	// ProviderRequestDuration observes provider call latency.
	ProviderRequestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace,
		Name:      "provider_request_duration_seconds",
		Help:      "Provider request latency in seconds.",
		Buckets:   []float64{.1, .25, .5, 1, 2.5, 5, 10, 30, 60, 120},
	}, []string{"provider", "model", "app", "mode"})

	// ProviderTokensTotal counts tokens consumed by provider and direction.
	ProviderTokensTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "provider_tokens_total",
		Help:      "Total tokens consumed.",
	}, []string{"provider", "model", "app", "direction"})

	// ProviderFallbacksTotal counts fallback attempts.
	ProviderFallbacksTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "provider_fallbacks_total",
		Help:      "Total number of fallback attempts.",
	}, []string{"app"})

	// ProviderRetriesTotal counts retry attempts.
	ProviderRetriesTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "provider_retries_total",
		Help:      "Total number of retry attempts.",
	}, []string{"model"})
)

// Auth metrics.
var (
	// AuthFailuresTotal counts authentication/authorization failures.
	AuthFailuresTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "auth_failures_total",
		Help:      "Total number of authentication/authorization failures.",
	}, []string{"reason"})
)

// RecordTokens records prompt and completion token counts.
func RecordTokens(provider, model, app string, promptTokens, completionTokens int) {
	if promptTokens > 0 {
		ProviderTokensTotal.WithLabelValues(provider, model, app, "prompt").Add(float64(promptTokens))
	}
	if completionTokens > 0 {
		ProviderTokensTotal.WithLabelValues(provider, model, app, "completion").Add(float64(completionTokens))
	}
}

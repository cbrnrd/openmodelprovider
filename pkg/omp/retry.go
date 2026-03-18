package omp

import (
	"context"
	"math/rand/v2"
	"time"

	"github.com/cbrnrd/openmodelprovider/pkg/metrics"
)

const (
	baseBackoff = 200 * time.Millisecond
	maxBackoff  = 5 * time.Second
)

func backoff(attempt int) time.Duration {
	d := baseBackoff << uint(attempt)
	if d > maxBackoff {
		d = maxBackoff
	}
	// Add up to 50% jitter.
	jitter := time.Duration(rand.Int64N(int64(d / 2)))
	return d + jitter
}

// CompleteWithRetry calls p.Complete with exponential backoff retries.
// If maxRetries is 0, the call is made once with no retry.
func CompleteWithRetry(ctx context.Context, p Provider, req Request, maxRetries int) (*Response, error) {
	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			metrics.ProviderRetriesTotal.WithLabelValues(req.Model).Inc()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt - 1)):
			}
		}
		resp, err := p.Complete(ctx, req)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, lastErr
		}
	}
	return nil, lastErr
}

// StreamWithRetry calls sp.CompleteStream with exponential backoff retries.
// Only the initial stream creation is retried — once the stream starts,
// mid-stream errors are delivered as StreamEvent values.
func StreamWithRetry(ctx context.Context, sp StreamingProvider, req Request, maxRetries int) (<-chan StreamEvent, error) {
	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			metrics.ProviderRetriesTotal.WithLabelValues(req.Model).Inc()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt - 1)):
			}
		}
		ch, err := sp.CompleteStream(ctx, req)
		if err == nil {
			return ch, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, lastErr
		}
	}
	return nil, lastErr
}

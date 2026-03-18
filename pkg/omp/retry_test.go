package omp_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/cbrnrd/openmodelprovider/pkg/omp"
)

type failNProvider struct {
	failCount int
	calls     int
	resp      *omp.Response
}

func (p *failNProvider) Complete(_ context.Context, _ omp.Request) (*omp.Response, error) {
	p.calls++
	if p.calls <= p.failCount {
		return nil, fmt.Errorf("transient error %d", p.calls)
	}
	return p.resp, nil
}

func TestCompleteWithRetrySuccess(t *testing.T) {
	p := &failNProvider{resp: &omp.Response{ID: "ok"}}
	resp, err := omp.CompleteWithRetry(context.Background(), p, omp.Request{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if resp.ID != "ok" {
		t.Errorf("expected ID ok, got %s", resp.ID)
	}
	if p.calls != 1 {
		t.Errorf("expected 1 call, got %d", p.calls)
	}
}

func TestCompleteWithRetryRecovers(t *testing.T) {
	p := &failNProvider{failCount: 2, resp: &omp.Response{ID: "ok"}}
	resp, err := omp.CompleteWithRetry(context.Background(), p, omp.Request{}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if resp.ID != "ok" {
		t.Errorf("expected ID ok, got %s", resp.ID)
	}
	if p.calls != 3 {
		t.Errorf("expected 3 calls (2 failures + 1 success), got %d", p.calls)
	}
}

func TestCompleteWithRetryExhausted(t *testing.T) {
	p := &failNProvider{failCount: 10, resp: &omp.Response{ID: "ok"}}
	_, err := omp.CompleteWithRetry(context.Background(), p, omp.Request{}, 2)
	if err == nil {
		t.Fatal("expected error after exhausting retries")
	}
	if p.calls != 3 {
		t.Errorf("expected 3 calls (1 initial + 2 retries), got %d", p.calls)
	}
}

func TestCompleteWithRetryContextCanceled(t *testing.T) {
	p := &failNProvider{failCount: 10, resp: &omp.Response{ID: "ok"}}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := omp.CompleteWithRetry(ctx, p, omp.Request{}, 10)
	if err == nil {
		t.Fatal("expected error when context is canceled")
	}
}

type failNStreamProvider struct {
	failNProvider
	events []omp.StreamEvent
}

func (p *failNStreamProvider) CompleteStream(_ context.Context, _ omp.Request) (<-chan omp.StreamEvent, error) {
	p.calls++
	if p.calls <= p.failCount {
		return nil, fmt.Errorf("stream error %d", p.calls)
	}
	ch := make(chan omp.StreamEvent, len(p.events))
	for _, ev := range p.events {
		ch <- ev
	}
	close(ch)
	return ch, nil
}

func TestStreamWithRetryRecovers(t *testing.T) {
	p := &failNStreamProvider{
		failNProvider: failNProvider{failCount: 1},
		events:        []omp.StreamEvent{{Type: omp.EventTextDelta, Delta: "hi"}},
	}
	ch, err := omp.StreamWithRetry(context.Background(), p, omp.Request{}, 2)
	if err != nil {
		t.Fatal(err)
	}
	ev := <-ch
	if ev.Delta != "hi" {
		t.Errorf("expected delta hi, got %s", ev.Delta)
	}
}

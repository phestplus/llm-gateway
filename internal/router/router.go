// Package router tries a priority-ordered list of providers for each
// request and falls back to the next one on failure.
//
// This is deliberately lighter than a full circuit breaker (see the
// api-gateway-circuit-breaker project for that pattern in depth): each
// provider just remembers the last time it failed, and gets skipped for a
// short cooldown window afterward, so a known-bad provider isn't retried on
// every single request while it's down. There's no half-open trial state
// and no failure-count threshold, a single failure starts the cooldown.
// That's a reasonable trade-off here because LLM providers fail in ways
// that tend to last (an outage, a rate limit) rather than flap request to
// request, so the extra state a full breaker tracks wouldn't change the
// routing decision much, it would just be more code proving the same
// thing this project already proved elsewhere.
package router

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/phestplus/llm-gateway/internal/provider"
)

type entry struct {
	provider      provider.Provider
	lastFailureAt time.Time
}

type Router struct {
	mu         sync.Mutex
	entries    []*entry
	skipWindow time.Duration
	now        func() time.Time
}

func New(providers []provider.Provider, skipWindow time.Duration) *Router {
	entries := make([]*entry, len(providers))
	for i, p := range providers {
		entries[i] = &entry{provider: p}
	}
	return &Router{entries: entries, skipWindow: skipWindow, now: time.Now}
}

// Complete tries each provider in priority order, skipping ones that
// failed recently, until one succeeds. If every provider is in its
// cooldown window, it tries all of them anyway rather than fail outright:
// having zero usable providers is worse than retrying one that might have
// recovered.
func (r *Router) Complete(ctx context.Context, req provider.CompletionRequest) (provider.CompletionResponse, error) {
	resp, err, triedAny := r.attempt(ctx, req, true)
	if triedAny {
		return resp, err
	}
	resp, err, _ = r.attempt(ctx, req, false)
	return resp, err
}

func (r *Router) attempt(ctx context.Context, req provider.CompletionRequest, respectCooldown bool) (provider.CompletionResponse, error, bool) {
	var lastErr error
	triedAny := false

	for _, e := range r.entries {
		if respectCooldown && r.inCooldown(e) {
			continue
		}
		triedAny = true

		resp, err := e.provider.Complete(ctx, req)
		if err == nil {
			r.clearFailure(e)
			return resp, nil, true
		}
		lastErr = err
		r.recordFailure(e)
	}

	if !triedAny {
		return provider.CompletionResponse{}, nil, false
	}
	return provider.CompletionResponse{}, fmt.Errorf("all providers failed, last error: %w", lastErr), true
}

func (r *Router) inCooldown(e *entry) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e.lastFailureAt.IsZero() {
		return false
	}
	return r.now().Sub(e.lastFailureAt) < r.skipWindow
}

func (r *Router) recordFailure(e *entry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e.lastFailureAt = r.now()
}

func (r *Router) clearFailure(e *entry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e.lastFailureAt = time.Time{}
}

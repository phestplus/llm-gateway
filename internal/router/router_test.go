package router

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/phestplus/llm-gateway/internal/provider"
)

type fakeProvider struct {
	name    string
	failing bool
	calls   int
}

func (f *fakeProvider) Name() string { return f.name }

func (f *fakeProvider) Complete(ctx context.Context, req provider.CompletionRequest) (provider.CompletionResponse, error) {
	f.calls++
	if f.failing {
		return provider.CompletionResponse{}, errors.New("simulated failure")
	}
	return provider.CompletionResponse{Content: "ok", Provider: f.name}, nil
}

func TestComplete_UsesFirstHealthyProvider(t *testing.T) {
	a := &fakeProvider{name: "a"}
	b := &fakeProvider{name: "b"}
	r := New([]provider.Provider{a, b}, time.Minute)

	resp, err := r.Complete(context.Background(), provider.CompletionRequest{})
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if resp.Provider != "a" {
		t.Fatalf("expected the first provider to serve the request, got %q", resp.Provider)
	}
	if b.calls != 0 {
		t.Fatalf("expected the second provider to never be called when the first succeeds, got %d calls", b.calls)
	}
}

func TestComplete_FallsBackOnFailure(t *testing.T) {
	a := &fakeProvider{name: "a", failing: true}
	b := &fakeProvider{name: "b"}
	r := New([]provider.Provider{a, b}, time.Minute)

	resp, err := r.Complete(context.Background(), provider.CompletionRequest{})
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if resp.Provider != "b" {
		t.Fatalf("expected fallback to the second provider, got %q", resp.Provider)
	}
}

func TestComplete_ReturnsErrorWhenAllProvidersFail(t *testing.T) {
	a := &fakeProvider{name: "a", failing: true}
	b := &fakeProvider{name: "b", failing: true}
	r := New([]provider.Provider{a, b}, time.Minute)

	if _, err := r.Complete(context.Background(), provider.CompletionRequest{}); err == nil {
		t.Fatal("expected an error when every provider fails, got nil")
	}
}

func TestComplete_SkipsProviderInCooldownAfterFailure(t *testing.T) {
	now := time.Now()
	a := &fakeProvider{name: "a", failing: true}
	b := &fakeProvider{name: "b"}
	r := New([]provider.Provider{a, b}, time.Minute)
	r.now = func() time.Time { return now }

	// First call: a fails, falls back to b, a's cooldown starts.
	if _, err := r.Complete(context.Background(), provider.CompletionRequest{}); err != nil {
		t.Fatalf("first Complete failed: %v", err)
	}
	if a.calls != 1 {
		t.Fatalf("expected a to be called once, got %d", a.calls)
	}

	// Second call, still within the cooldown window: a should be skipped
	// entirely, not called again.
	if _, err := r.Complete(context.Background(), provider.CompletionRequest{}); err != nil {
		t.Fatalf("second Complete failed: %v", err)
	}
	if a.calls != 1 {
		t.Fatalf("expected a to still be skipped during its cooldown, got %d calls", a.calls)
	}
}

func TestComplete_RetriesAfterCooldownElapses(t *testing.T) {
	now := time.Now()
	a := &fakeProvider{name: "a", failing: true}
	r := New([]provider.Provider{a}, time.Minute)
	r.now = func() time.Time { return now }

	r.Complete(context.Background(), provider.CompletionRequest{})
	if a.calls != 1 {
		t.Fatalf("expected 1 call, got %d", a.calls)
	}

	now = now.Add(2 * time.Minute)
	a.failing = false
	resp, err := r.Complete(context.Background(), provider.CompletionRequest{})
	if err != nil {
		t.Fatalf("expected the provider to be retried after its cooldown elapsed: %v", err)
	}
	if resp.Provider != "a" {
		t.Fatalf("expected provider a to serve the request, got %q", resp.Provider)
	}
}

func TestComplete_TriesEverythingAnywayWhenAllInCooldown(t *testing.T) {
	now := time.Now()
	a := &fakeProvider{name: "a", failing: true}
	r := New([]provider.Provider{a}, time.Minute)
	r.now = func() time.Time { return now }

	r.Complete(context.Background(), provider.CompletionRequest{}) // a fails, enters cooldown
	if a.calls != 1 {
		t.Fatalf("expected 1 call, got %d", a.calls)
	}

	// Still within cooldown, but it's the only provider there is: the
	// router should try it anyway rather than fail with zero attempts.
	a.failing = false
	resp, err := r.Complete(context.Background(), provider.CompletionRequest{})
	if err != nil {
		t.Fatalf("expected the only provider to be tried even mid-cooldown: %v", err)
	}
	if resp.Provider != "a" || a.calls != 2 {
		t.Fatalf("expected the sole provider to be retried, got resp=%+v calls=%d", resp, a.calls)
	}
}

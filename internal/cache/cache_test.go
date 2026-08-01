package cache

import (
	"testing"
	"time"

	"github.com/phestplus/llm-gateway/internal/provider"
)

func TestKey_SameRequestProducesSameKey(t *testing.T) {
	req := provider.CompletionRequest{Model: "m", Messages: []provider.Message{{Role: "user", Content: "hi"}}}
	first := Key(req)
	second := Key(req)
	if first != second {
		t.Fatal("expected identical requests to produce identical keys")
	}
}

func TestKey_DifferentContentProducesDifferentKey(t *testing.T) {
	a := provider.CompletionRequest{Model: "m", Messages: []provider.Message{{Role: "user", Content: "hi"}}}
	b := provider.CompletionRequest{Model: "m", Messages: []provider.Message{{Role: "user", Content: "bye"}}}
	if Key(a) == Key(b) {
		t.Fatal("expected different message content to produce different keys")
	}
}

func TestGetSet_HitAfterSetMissBeforeAndAfterExpiry(t *testing.T) {
	now := time.Now()
	c := New(time.Minute)
	c.now = func() time.Time { return now }

	key := "some-key"
	if _, found := c.Get(key); found {
		t.Fatal("expected a miss before Set was ever called")
	}

	resp := provider.CompletionResponse{Content: "cached answer", Provider: "mock"}
	c.Set(key, resp)

	got, found := c.Get(key)
	if !found {
		t.Fatal("expected a hit right after Set")
	}
	if got.Content != "cached answer" {
		t.Fatalf("expected cached content to round-trip, got %q", got.Content)
	}

	now = now.Add(2 * time.Minute)
	if _, found := c.Get(key); found {
		t.Fatal("expected a miss after the TTL has elapsed")
	}
}

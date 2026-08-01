// Package cache stores completions for identical requests so a repeated
// prompt doesn't cost another provider call. This is a simple in-memory,
// TTL-based cache, not the Redis-backed cache-aside pattern from the
// cache-aside-catalog project: the interesting part of this project is
// that caching an LLM response directly saves real, metered cost, not the
// caching mechanism itself, and an in-process cache is enough to prove
// that. A gateway running as multiple replicas would want a shared cache
// so a cache hit on one replica helps the others too, the same trade-off
// documented for the rate limiter in api-gateway-circuit-breaker.
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"

	"github.com/phestplus/llm-gateway/internal/provider"
)

type entry struct {
	resp      provider.CompletionResponse
	expiresAt time.Time
}

type Cache struct {
	mu      sync.RWMutex
	entries map[string]entry
	ttl     time.Duration
	now     func() time.Time
}

func New(ttl time.Duration) *Cache {
	return &Cache{
		entries: make(map[string]entry),
		ttl:     ttl,
		now:     time.Now,
	}
}

// Key hashes the model and message content into a cache key. Two requests
// with the same model and messages produce the same key regardless of
// which tenant sent them, since the completion would be identical either
// way.
func Key(req provider.CompletionRequest) string {
	h := sha256.New()
	h.Write([]byte(req.Model))
	for _, m := range req.Messages {
		h.Write([]byte{0})
		h.Write([]byte(m.Role))
		h.Write([]byte{0})
		h.Write([]byte(m.Content))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (c *Cache) Get(key string) (provider.CompletionResponse, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.entries[key]
	if !ok || c.now().After(e.expiresAt) {
		return provider.CompletionResponse{}, false
	}
	return e.resp, true
}

func (c *Cache) Set(key string, resp provider.CompletionResponse) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = entry{resp: resp, expiresAt: c.now().Add(c.ttl)}
}

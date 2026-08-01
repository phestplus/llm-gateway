// Package provider defines the interface every LLM backend implements,
// so the gateway's routing, fallback, caching, and cost tracking never
// need to know which actual provider they're talking to.
package provider

import "context"

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type CompletionRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
}

type CompletionResponse struct {
	Content      string
	InputTokens  int
	OutputTokens int
	// Provider is filled in by whichever adapter actually served the
	// request, not the caller, so the gateway can report which one won
	// after fallback.
	Provider string
}

// Provider is implemented by every LLM backend: the real Anthropic and
// OpenAI adapters, and the mock provider used for the free, self-contained
// end-to-end demo. All three are interchangeable from the gateway's point
// of view.
type Provider interface {
	Name() string
	Complete(ctx context.Context, req CompletionRequest) (CompletionResponse, error)
}

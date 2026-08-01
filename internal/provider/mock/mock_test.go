package mock

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/phestplus/llm-gateway/internal/provider"
)

func TestComplete_ParsesSuccessResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/complete" {
			t.Errorf("expected request to /v1/complete, got %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content":       "hello from mock",
			"input_tokens":  7,
			"output_tokens": 3,
		})
	}))
	defer srv.Close()

	p := New("mock-a", srv.URL, srv.Client())
	resp, err := p.Complete(context.Background(), provider.CompletionRequest{
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if resp.Content != "hello from mock" || resp.InputTokens != 7 || resp.OutputTokens != 3 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if resp.Provider != "mock-a" {
		t.Fatalf("expected provider label %q, got %q", "mock-a", resp.Provider)
	}
}

func TestComplete_NonOKStatusReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	p := New("mock-a", srv.URL, srv.Client())
	if _, err := p.Complete(context.Background(), provider.CompletionRequest{}); err == nil {
		t.Fatal("expected an error for a non-200 response, got nil")
	}
}

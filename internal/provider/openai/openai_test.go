package openai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/phestplus/llm-gateway/internal/provider"
)

func fakeOpenAIServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func TestComplete_SendsExpectedRequestAndParsesResponse(t *testing.T) {
	var gotHeaders http.Header
	var gotBody openaiRequest

	srv := fakeOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header
		_ = json.NewDecoder(r.Body).Decode(&gotBody)

		w.Header().Set("Content-Type", "application/json")
		resp := openaiResponse{}
		resp.Choices = []struct {
			Message openaiMessage `json:"message"`
		}{{Message: openaiMessage{Role: "assistant", Content: "hello from gpt"}}}
		resp.Usage.PromptTokens = 10
		resp.Usage.CompletionTokens = 5
		_ = json.NewEncoder(w).Encode(resp)
	})

	p := New("test-key", "gpt-4o-mini")
	p.BaseURL = srv.URL

	resp, err := p.Complete(context.Background(), provider.CompletionRequest{
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}

	if gotHeaders.Get("Authorization") != "Bearer test-key" {
		t.Errorf("expected Authorization header to carry the API key, got %q", gotHeaders.Get("Authorization"))
	}
	if gotBody.Model != "gpt-4o-mini" {
		t.Errorf("expected default model to be used, got %q", gotBody.Model)
	}

	if resp.Content != "hello from gpt" {
		t.Errorf("expected parsed content %q, got %q", "hello from gpt", resp.Content)
	}
	if resp.InputTokens != 10 || resp.OutputTokens != 5 {
		t.Errorf("expected token counts 10/5, got %d/%d", resp.InputTokens, resp.OutputTokens)
	}
	if resp.Provider != "openai" {
		t.Errorf("expected provider label %q, got %q", "openai", resp.Provider)
	}
}

func TestComplete_NoChoicesReturnsError(t *testing.T) {
	srv := fakeOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(openaiResponse{})
	})

	p := New("test-key", "gpt-4o-mini")
	p.BaseURL = srv.URL

	if _, err := p.Complete(context.Background(), provider.CompletionRequest{}); err == nil {
		t.Fatal("expected an error when the response has no choices, got nil")
	}
}

func TestComplete_NonOKStatusReturnsError(t *testing.T) {
	srv := fakeOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})

	p := New("test-key", "gpt-4o-mini")
	p.BaseURL = srv.URL

	if _, err := p.Complete(context.Background(), provider.CompletionRequest{}); err == nil {
		t.Fatal("expected an error for a non-200 response, got nil")
	}
}

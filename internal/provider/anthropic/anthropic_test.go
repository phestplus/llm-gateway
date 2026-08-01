package anthropic

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/phestplus/llm-gateway/internal/provider"
)

// fakeAnthropicServer replicates the shape of a real Anthropic Messages API
// response closely enough to prove the adapter builds a correct request and
// parses a correct response, without ever calling the real API.
func fakeAnthropicServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func TestComplete_SendsExpectedRequestAndParsesResponse(t *testing.T) {
	var gotHeaders http.Header
	var gotBody anthropicRequest

	srv := fakeAnthropicServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header
		_ = json.NewDecoder(r.Body).Decode(&gotBody)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(anthropicResponse{
			Content: []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{{Type: "text", Text: "hello from claude"}},
			Usage: struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			}{InputTokens: 12, OutputTokens: 4},
		})
	})

	p := New("test-key", "claude-3-5-haiku-20241022")
	p.BaseURL = srv.URL

	resp, err := p.Complete(context.Background(), provider.CompletionRequest{
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}

	if gotHeaders.Get("x-api-key") != "test-key" {
		t.Errorf("expected x-api-key header to be set, got %q", gotHeaders.Get("x-api-key"))
	}
	if gotHeaders.Get("anthropic-version") == "" {
		t.Error("expected anthropic-version header to be set")
	}
	if gotBody.Model != "claude-3-5-haiku-20241022" {
		t.Errorf("expected default model to be used, got %q", gotBody.Model)
	}
	if len(gotBody.Messages) != 1 || gotBody.Messages[0].Content != "hi" {
		t.Errorf("expected the message to be forwarded, got %+v", gotBody.Messages)
	}

	if resp.Content != "hello from claude" {
		t.Errorf("expected parsed content %q, got %q", "hello from claude", resp.Content)
	}
	if resp.InputTokens != 12 || resp.OutputTokens != 4 {
		t.Errorf("expected token counts 12/4, got %d/%d", resp.InputTokens, resp.OutputTokens)
	}
	if resp.Provider != "anthropic" {
		t.Errorf("expected provider label %q, got %q", "anthropic", resp.Provider)
	}
}

func TestComplete_RequestModelOverridesDefault(t *testing.T) {
	var gotBody anthropicRequest
	srv := fakeAnthropicServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_ = json.NewEncoder(w).Encode(anthropicResponse{})
	})

	p := New("test-key", "claude-default")
	p.BaseURL = srv.URL

	_, err := p.Complete(context.Background(), provider.CompletionRequest{
		Model:    "claude-override",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if gotBody.Model != "claude-override" {
		t.Errorf("expected request model to override the provider default, got %q", gotBody.Model)
	}
}

func TestComplete_NonOKStatusReturnsError(t *testing.T) {
	srv := fakeAnthropicServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	p := New("test-key", "claude-default")
	p.BaseURL = srv.URL

	if _, err := p.Complete(context.Background(), provider.CompletionRequest{}); err == nil {
		t.Fatal("expected an error for a non-200 response, got nil")
	}
}

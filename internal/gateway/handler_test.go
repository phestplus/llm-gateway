package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/phestplus/llm-gateway/internal/cache"
	"github.com/phestplus/llm-gateway/internal/cost"
	"github.com/phestplus/llm-gateway/internal/provider"
	"github.com/phestplus/llm-gateway/internal/router"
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
	return provider.CompletionResponse{Content: "an answer", Provider: f.name, InputTokens: 10, OutputTokens: 5}, nil
}

func newTestHandler(providers ...provider.Provider) (*Handler, []provider.Provider) {
	ps := make([]provider.Provider, len(providers))
	copy(ps, providers)
	r := router.New(ps, time.Minute)
	c := cache.New(time.Minute)
	tracker := cost.NewTracker()
	return NewHandler(r, c, tracker), ps
}

func doJSON(t *testing.T, mux *http.ServeMux, method, path string, tenant string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("failed to marshal body: %v", err)
		}
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if tenant != "" {
		req.Header.Set("X-Tenant-ID", tenant)
	}
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	return rr
}

func TestComplete_RequiresTenantHeader(t *testing.T) {
	h, _ := newTestHandler(&fakeProvider{name: "a"})
	mux := http.NewServeMux()
	h.Register(mux)

	rr := doJSON(t, mux, http.MethodPost, "/v1/complete", "", provider.CompletionRequest{
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without a tenant header, got %d", rr.Code)
	}
}

func TestComplete_RequiresNonEmptyMessages(t *testing.T) {
	h, _ := newTestHandler(&fakeProvider{name: "a"})
	mux := http.NewServeMux()
	h.Register(mux)

	rr := doJSON(t, mux, http.MethodPost, "/v1/complete", "tenant-1", provider.CompletionRequest{})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty messages, got %d", rr.Code)
	}
}

func TestComplete_SuccessTracksUsageAndReturnsAnswer(t *testing.T) {
	h, _ := newTestHandler(&fakeProvider{name: "a"})
	mux := http.NewServeMux()
	h.Register(mux)

	rr := doJSON(t, mux, http.MethodPost, "/v1/complete", "tenant-1", provider.CompletionRequest{
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp completeResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Cached {
		t.Fatal("expected the first request to not be a cache hit")
	}
	if resp.Provider != "a" {
		t.Fatalf("expected provider %q, got %q", "a", resp.Provider)
	}

	usageRR := doJSON(t, mux, http.MethodGet, "/usage/tenant-1", "", nil)
	var usage map[string]cost.Usage
	if err := json.Unmarshal(usageRR.Body.Bytes(), &usage); err != nil {
		t.Fatalf("failed to decode usage: %v", err)
	}
	if usage["a"].Requests != 1 {
		t.Fatalf("expected 1 request tracked for provider a, got %d", usage["a"].Requests)
	}
}

func TestComplete_SecondIdenticalRequestIsACacheHitAndDoesNotCallProvider(t *testing.T) {
	fp := &fakeProvider{name: "a"}
	h, _ := newTestHandler(fp)
	mux := http.NewServeMux()
	h.Register(mux)

	req := provider.CompletionRequest{Messages: []provider.Message{{Role: "user", Content: "hi"}}}
	doJSON(t, mux, http.MethodPost, "/v1/complete", "tenant-1", req)
	if fp.calls != 1 {
		t.Fatalf("expected 1 provider call after the first request, got %d", fp.calls)
	}

	rr := doJSON(t, mux, http.MethodPost, "/v1/complete", "tenant-1", req)
	var resp completeResponse
	json.Unmarshal(rr.Body.Bytes(), &resp)
	if !resp.Cached {
		t.Fatal("expected the second identical request to be served from cache")
	}
	if fp.calls != 1 {
		t.Fatalf("expected the provider to not be called again on a cache hit, got %d calls", fp.calls)
	}
}

func TestComplete_AllProvidersFailingReturns502(t *testing.T) {
	h, _ := newTestHandler(&fakeProvider{name: "a", failing: true})
	mux := http.NewServeMux()
	h.Register(mux)

	rr := doJSON(t, mux, http.MethodPost, "/v1/complete", "tenant-1", provider.CompletionRequest{
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if rr.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 when every provider fails, got %d", rr.Code)
	}
}

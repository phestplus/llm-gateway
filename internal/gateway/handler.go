// Package gateway wires the router, cache, and cost tracker together into
// the actual HTTP surface: POST /v1/complete and GET /usage/{tenant}.
package gateway

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/phestplus/llm-gateway/internal/cache"
	"github.com/phestplus/llm-gateway/internal/cost"
	"github.com/phestplus/llm-gateway/internal/metrics"
	"github.com/phestplus/llm-gateway/internal/provider"
	"github.com/phestplus/llm-gateway/internal/router"
)

type Handler struct {
	router  *router.Router
	cache   *cache.Cache
	tracker *cost.Tracker
}

func NewHandler(r *router.Router, c *cache.Cache, tracker *cost.Tracker) *Handler {
	return &Handler{router: r, cache: c, tracker: tracker}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/complete", h.complete)
	mux.HandleFunc("GET /usage/{tenant}", h.usage)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

type completeResponse struct {
	Content      string `json:"content"`
	Provider     string `json:"provider"`
	Cached       bool   `json:"cached"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
}

func (h *Handler) complete(w http.ResponseWriter, r *http.Request) {
	start := time.Now()

	tenant := r.Header.Get("X-Tenant-ID")
	if tenant == "" {
		writeError(w, http.StatusBadRequest, "X-Tenant-ID header is required")
		return
	}

	var req provider.CompletionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.Messages) == 0 {
		writeError(w, http.StatusBadRequest, "messages must not be empty")
		return
	}

	key := cache.Key(req)
	if cached, found := h.cache.Get(key); found {
		metrics.Requests.WithLabelValues("cache_hit").Inc()
		metrics.RequestDuration.WithLabelValues("cache_hit").Observe(time.Since(start).Seconds())
		writeJSON(w, http.StatusOK, completeResponse{
			Content:      cached.Content,
			Provider:     cached.Provider,
			Cached:       true,
			InputTokens:  cached.InputTokens,
			OutputTokens: cached.OutputTokens,
		})
		return
	}

	resp, err := h.router.Complete(r.Context(), req)
	if err != nil {
		metrics.Requests.WithLabelValues("error").Inc()
		metrics.RequestDuration.WithLabelValues("error").Observe(time.Since(start).Seconds())
		writeError(w, http.StatusBadGateway, "all providers failed: "+err.Error())
		return
	}

	h.cache.Set(key, resp)
	h.tracker.Record(tenant, resp.Provider, resp.InputTokens, resp.OutputTokens)
	metrics.EstimatedCostUSD.WithLabelValues(tenant, resp.Provider).Add(cost.Estimate(resp.Provider, resp.InputTokens, resp.OutputTokens))

	metrics.Requests.WithLabelValues(resp.Provider).Inc()
	metrics.RequestDuration.WithLabelValues(resp.Provider).Observe(time.Since(start).Seconds())

	writeJSON(w, http.StatusOK, completeResponse{
		Content:      resp.Content,
		Provider:     resp.Provider,
		Cached:       false,
		InputTokens:  resp.InputTokens,
		OutputTokens: resp.OutputTokens,
	})
}

func (h *Handler) usage(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	writeJSON(w, http.StatusOK, h.tracker.Snapshot(tenant))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

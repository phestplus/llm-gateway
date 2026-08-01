// Command mockprovider simulates an LLM provider's HTTP API: it accepts a
// completion request and returns a canned response with plausible token
// counts, after a configurable artificial delay. It exists so the gateway's
// fallback and caching behavior can be demonstrated end to end for free,
// with no real API key and no real cost, the same way cmd/upstream in the
// api-gateway-circuit-breaker project stands in for a real backend. Two
// instances of this run in docker-compose so the simulation can fail one
// and prove the gateway falls back to the other.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

type completionRequest struct {
	Model    string `json:"model"`
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

type completionResponse struct {
	Content      string `json:"content"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
}

func main() {
	name := envOr("NAME", "mock")
	port := envOr("PORT", "9100")

	var failing atomic.Bool

	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("POST /chaos/fail", func(w http.ResponseWriter, r *http.Request) {
		failing.Store(true)
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /chaos/recover", func(w http.ResponseWriter, r *http.Request) {
		failing.Store(false)
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("POST /v1/complete", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond) // pretend this costs something to compute

		if failing.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "simulated provider outage"})
			return
		}

		var req completionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		var promptWords int
		for _, m := range req.Messages {
			promptWords += len(strings.Fields(m.Content))
		}
		// Not real tokenization, just a plausible, deterministic stand-in
		// so cost tracking has consistent numbers to work with in tests
		// and the simulation.
		inputTokens := promptWords * 4 / 3
		if inputTokens == 0 {
			inputTokens = 1
		}
		content := "This is a simulated response from " + name + "."
		outputTokens := len(strings.Fields(content)) * 4 / 3

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(completionResponse{
			Content:      content,
			InputTokens:  inputTokens,
			OutputTokens: outputTokens,
		})
	})

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("mockprovider %s listening on :%s", name, port)
	log.Fatal(srv.ListenAndServe())
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// Command gateway runs the LLM gateway: provider-agnostic routing with
// automatic fallback, response caching, and per-tenant cost tracking, in
// front of one or more LLM providers.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/phestplus/llm-gateway/internal/cache"
	"github.com/phestplus/llm-gateway/internal/config"
	"github.com/phestplus/llm-gateway/internal/cost"
	"github.com/phestplus/llm-gateway/internal/gateway"
	"github.com/phestplus/llm-gateway/internal/metrics"
	"github.com/phestplus/llm-gateway/internal/provider"
	"github.com/phestplus/llm-gateway/internal/provider/anthropic"
	"github.com/phestplus/llm-gateway/internal/provider/mock"
	"github.com/phestplus/llm-gateway/internal/provider/openai"
	"github.com/phestplus/llm-gateway/internal/router"
)

func main() {
	configPath := envOr("CONFIG_PATH", "llmgateway.config.json")
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	providers, err := buildProviders(cfg.Providers)
	if err != nil {
		log.Fatalf("failed to build providers: %v", err)
	}

	r := router.New(providers, cfg.Cooldown())
	c := cache.New(cfg.CacheTTL())
	tracker := cost.NewTracker()

	handler := gateway.NewHandler(r, c, tracker)
	promRegistry := metrics.NewRegistry()

	mux := http.NewServeMux()
	handler.Register(mux)
	mux.Handle("GET /metrics", promhttp.HandlerFor(promRegistry, promhttp.HandlerOpts{}))

	port := envOr("PORT", "8080")
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		names := make([]string, len(providers))
		for i, p := range providers {
			names[i] = p.Name()
		}
		log.Printf("llm-gateway listening on :%s with providers %v", port, names)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	log.Println("shutting down")
	_ = srv.Shutdown(shutdownCtx)
}

func buildProviders(configs []config.ProviderConfig) ([]provider.Provider, error) {
	providers := make([]provider.Provider, 0, len(configs))
	for _, pc := range configs {
		switch pc.Type {
		case "mock":
			providers = append(providers, mock.New(pc.Name, pc.BaseURL, &http.Client{Timeout: 5 * time.Second}))
		case "anthropic":
			key := os.Getenv("ANTHROPIC_API_KEY")
			if key == "" {
				return nil, fmt.Errorf("provider %q requires ANTHROPIC_API_KEY to be set", pc.Name)
			}
			providers = append(providers, anthropic.New(key, pc.Model))
		case "openai":
			key := os.Getenv("OPENAI_API_KEY")
			if key == "" {
				return nil, fmt.Errorf("provider %q requires OPENAI_API_KEY to be set", pc.Name)
			}
			providers = append(providers, openai.New(key, pc.Model))
		default:
			return nil, fmt.Errorf("unknown provider type %q", pc.Type)
		}
	}
	return providers, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

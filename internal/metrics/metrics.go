// Package metrics exposes Prometheus instrumentation for the gateway.
package metrics

import "github.com/prometheus/client_golang/prometheus"

var (
	Requests = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "llmgw_requests_total",
			Help: "Completion requests, labeled by outcome (cache_hit, provider name on success, or error).",
		},
		[]string{"outcome"},
	)

	RequestDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "llmgw_request_duration_seconds",
			Help:    "Time to serve a completion request, labeled by outcome.",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"outcome"},
	)

	EstimatedCostUSD = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "llmgw_estimated_cost_usd_total",
			Help: "Estimated cumulative spend, labeled by tenant and provider.",
		},
		[]string{"tenant", "provider"},
	)
)

func NewRegistry() *prometheus.Registry {
	r := prometheus.NewRegistry()
	r.MustRegister(Requests, RequestDuration, EstimatedCostUSD)
	return r
}

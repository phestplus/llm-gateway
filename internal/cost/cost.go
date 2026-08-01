// Package cost estimates spend per tenant per provider from token counts.
//
// The pricing table below reflects public per-token pricing at the time
// this was written. Providers change pricing over time, so treat these as
// illustrative, not a source of truth for a real bill; a production
// version of this would pull current pricing from a config file or the
// provider's billing API instead of a hardcoded table.
package cost

import "sync"

type Pricing struct {
	InputPerMillionUSD  float64
	OutputPerMillionUSD float64
}

var PricingTable = map[string]Pricing{
	"anthropic": {InputPerMillionUSD: 0.80, OutputPerMillionUSD: 4.00},
	"openai":    {InputPerMillionUSD: 0.15, OutputPerMillionUSD: 0.60},
}

func Estimate(providerName string, inputTokens, outputTokens int) float64 {
	p, ok := PricingTable[providerName]
	if !ok {
		// Providers with no pricing entry (the mock providers used in the
		// demo) are treated as free rather than erroring, since the point
		// of the demo is to prove the tracking mechanics work, not to
		// price a fake provider.
		return 0
	}
	return float64(inputTokens)/1_000_000*p.InputPerMillionUSD +
		float64(outputTokens)/1_000_000*p.OutputPerMillionUSD
}

type Usage struct {
	Requests         int     `json:"requests"`
	InputTokens      int     `json:"input_tokens"`
	OutputTokens     int     `json:"output_tokens"`
	EstimatedCostUSD float64 `json:"estimated_cost_usd"`
}

// Tracker accumulates usage per tenant per provider in memory. Like the
// cache, this resets on restart and isn't shared across replicas; a
// production billing system would persist this rather than hold it in a
// process's memory.
type Tracker struct {
	mu    sync.Mutex
	usage map[string]map[string]*Usage
}

func NewTracker() *Tracker {
	return &Tracker{usage: make(map[string]map[string]*Usage)}
}

func (t *Tracker) Record(tenant, providerName string, inputTokens, outputTokens int) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.usage[tenant] == nil {
		t.usage[tenant] = make(map[string]*Usage)
	}
	u := t.usage[tenant][providerName]
	if u == nil {
		u = &Usage{}
		t.usage[tenant][providerName] = u
	}
	u.Requests++
	u.InputTokens += inputTokens
	u.OutputTokens += outputTokens
	u.EstimatedCostUSD += Estimate(providerName, inputTokens, outputTokens)
}

// Snapshot returns a copy of a tenant's usage per provider, safe for the
// caller to serialize without holding the tracker's lock.
func (t *Tracker) Snapshot(tenant string) map[string]Usage {
	t.mu.Lock()
	defer t.mu.Unlock()

	out := make(map[string]Usage, len(t.usage[tenant]))
	for providerName, u := range t.usage[tenant] {
		out[providerName] = *u
	}
	return out
}

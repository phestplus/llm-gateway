// Command simulate drives real traffic through the running gateway stack
// (gateway + 2 mock provider instances via docker-compose) to prove, end
// to end, that provider-agnostic fallback, response caching, and
// per-tenant cost tracking all actually work against the real running
// stack, not against mocks in a unit test.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/phestplus/llm-gateway/internal/cost"
	"github.com/phestplus/llm-gateway/internal/provider"
)

const (
	gatewayURL = "http://localhost:8080"
	mockAURL   = "http://localhost:9101"
)

func main() {
	fmt.Println("== 1. Waiting for the gateway to become healthy ==")
	if err := waitHealthy(gatewayURL+"/healthz", 30*time.Second); err != nil {
		fatalf("gateway never became healthy: %v", err)
	}
	fmt.Println("gateway is up")

	fmt.Println("\n== 2. First request is a cache miss served by the first provider ==")
	resp1 := complete("tenant-1", "What is a circuit breaker?")
	if resp1.Cached {
		fatalf("expected the first request to not be a cache hit")
	}
	if resp1.Provider != "mock-a" {
		fatalf("expected the first-priority provider mock-a to serve the request, got %q", resp1.Provider)
	}
	fmt.Printf("served by %s, cached=%v\n", resp1.Provider, resp1.Cached)

	fmt.Println("\n== 3. An identical request is served from cache, no new provider usage recorded ==")
	resp2 := complete("tenant-1", "What is a circuit breaker?")
	if !resp2.Cached {
		fatalf("expected the second identical request to be a cache hit")
	}
	usage := fetchUsage("tenant-1")
	if usage["mock-a"].Requests != 1 {
		fatalf("expected mock-a's tracked request count to stay at 1 after a cache hit, got %d", usage["mock-a"].Requests)
	}
	fmt.Println("cache hit confirmed, provider usage count did not increase")

	fmt.Println("\n== 4. A different prompt is a fresh cache miss ==")
	resp3 := complete("tenant-1", "What is service discovery?")
	if resp3.Cached {
		fatalf("expected a different prompt to miss the cache")
	}
	usage = fetchUsage("tenant-1")
	if usage["mock-a"].Requests != 2 {
		fatalf("expected mock-a's request count to reach 2, got %d", usage["mock-a"].Requests)
	}
	fmt.Println("new prompt correctly bypassed the cache")

	fmt.Println("\n== 5. Provider fallback: mock-a fails, mock-b serves instead ==")
	if status, _ := rawRequest(http.MethodPost, mockAURL+"/chaos/fail", nil); status != http.StatusOK {
		fatalf("failed to enable chaos on mock-a")
	}
	resp4 := complete("tenant-1", "What is exponential backoff?")
	if resp4.Provider != "mock-b" {
		fatalf("expected fallback to mock-b while mock-a is down, got %q", resp4.Provider)
	}
	fmt.Println("mock-a down, request served by mock-b as expected")

	fmt.Println("\n== 6. mock-a stays skipped during its cooldown window ==")
	resp5 := complete("tenant-1", "What is a token bucket?")
	if resp5.Provider != "mock-b" {
		fatalf("expected mock-a to still be skipped during cooldown, got provider %q", resp5.Provider)
	}
	fmt.Println("still routed to mock-b, mock-a correctly skipped during cooldown")

	fmt.Println("\n== 7. mock-a rejoins rotation after recovering and its cooldown elapsing ==")
	if status, _ := rawRequest(http.MethodPost, mockAURL+"/chaos/recover", nil); status != http.StatusOK {
		fatalf("failed to clear chaos on mock-a")
	}
	fmt.Println("mock-a recovered, waiting for the cooldown window to elapse...")
	time.Sleep(6 * time.Second)
	resp6 := complete("tenant-1", "What is a token bucket, freshly asked?")
	if resp6.Provider != "mock-a" {
		fatalf("expected mock-a to be back in rotation as the first-priority provider, got %q", resp6.Provider)
	}
	fmt.Println("mock-a back in rotation")

	fmt.Println("\n== 8. Cost tracking: mock providers are correctly treated as free ==")
	usage = fetchUsage("tenant-1")
	totalRequests := 0
	totalCost := 0.0
	for name, u := range usage {
		fmt.Printf("  %s: %d requests, %d input tokens, %d output tokens, $%.4f estimated\n",
			name, u.Requests, u.InputTokens, u.OutputTokens, u.EstimatedCostUSD)
		totalRequests += u.Requests
		totalCost += u.EstimatedCostUSD
	}
	if totalRequests == 0 {
		fatalf("expected some usage to have been tracked for tenant-1")
	}
	if totalCost != 0 {
		fatalf("expected mock providers (absent from the pricing table) to be tracked as free, got $%.4f", totalCost)
	}
	fmt.Println("usage tracked correctly, cost is $0 as expected since mock providers aren't in the pricing table")

	fmt.Println("\nAll simulation phases completed successfully.")
}

func complete(tenant, prompt string) completeResponse {
	body, _ := json.Marshal(provider.CompletionRequest{
		Messages: []provider.Message{{Role: "user", Content: prompt}},
	})
	req, err := http.NewRequest(http.MethodPost, gatewayURL+"/v1/complete", bytes.NewReader(body))
	if err != nil {
		fatalf("failed to build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", tenant)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		fatalf("expected 200, got %d: %s", resp.StatusCode, string(respBody))
	}

	var out completeResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		fatalf("failed to parse response: %v", err)
	}
	return out
}

type completeResponse struct {
	Content      string `json:"content"`
	Provider     string `json:"provider"`
	Cached       bool   `json:"cached"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
}

func fetchUsage(tenant string) map[string]cost.Usage {
	status, body := rawRequest(http.MethodGet, gatewayURL+"/usage/"+tenant, nil)
	if status != http.StatusOK {
		fatalf("expected 200 from /usage, got %d", status)
	}
	var usage map[string]cost.Usage
	if err := json.Unmarshal(body, &usage); err != nil {
		fatalf("failed to parse usage response: %v", err)
	}
	return usage
}

func rawRequest(method, url string, body io.Reader) (int, []byte) {
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		fatalf("failed to build request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fatalf("request to %s failed: %v", url, err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, respBody
}

func waitHealthy(url string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		} else {
			lastErr = err
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("timed out, last error: %v", lastErr)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

// Package mock implements provider.Provider against the cmd/mockprovider
// HTTP service, used for the free, self-contained end-to-end demo.
package mock

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/phestplus/llm-gateway/internal/provider"
)

type Provider struct {
	name    string
	baseURL string
	client  *http.Client
}

func New(name, baseURL string, client *http.Client) *Provider {
	return &Provider{name: name, baseURL: baseURL, client: client}
}

func (p *Provider) Name() string { return p.name }

func (p *Provider) Complete(ctx context.Context, req provider.CompletionRequest) (provider.CompletionResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return provider.CompletionResponse{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/v1/complete", bytes.NewReader(body))
	if err != nil {
		return provider.CompletionResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return provider.CompletionResponse{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return provider.CompletionResponse{}, fmt.Errorf("mock provider %s returned status %d", p.name, resp.StatusCode)
	}

	var out struct {
		Content      string `json:"content"`
		InputTokens  int    `json:"input_tokens"`
		OutputTokens int    `json:"output_tokens"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return provider.CompletionResponse{}, err
	}

	return provider.CompletionResponse{
		Content:      out.Content,
		InputTokens:  out.InputTokens,
		OutputTokens: out.OutputTokens,
		Provider:     p.name,
	}, nil
}

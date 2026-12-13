package models

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ModelInfo is the rich per-model metadata fetched from an upstream's
// OpenAI-compatible /v1/models endpoint. All fields except ID are optional:
// gateways differ in what they report, and a missing field keeps the TUI on
// its placeholder display instead of failing.
type ModelInfo struct {
	ID string

	// token limits, when reported
	ContextWindow   int64
	MaxOutputTokens int64

	// per-token pricing, when reported (USD)
	InputCostPerToken      float64
	OutputCostPerToken     float64
	CacheReadCostPerToken  float64
	CacheWriteCostPerToken float64

	// thinking / reasoning levels, when reported; Reasoning is the
	// capabilities.reasoning flag when levels are not listed
	ThinkingLevels []string
	Reasoning      bool
}

// upstreamModels is the OpenAI models.list response. The gateway puts the
// rich fields under a per-entry "metadata" object; plain OpenAI entries
// have only "id". Missing fields decode to zero values, never an error.
type upstreamModels struct {
	Data []upstreamModel `json:"data"`
}

type upstreamModel struct {
	ID       string                `json:"id"`
	Metadata upstreamModelMetadata `json:"metadata"`
}

type upstreamModelMetadata struct {
	ContextWindow   int64                     `json:"context_window"`
	MaxOutputTokens int64                     `json:"max_output_tokens"`
	Capabilities    upstreamModelCapabilities `json:"capabilities"`
	Pricing         upstreamModelPricing      `json:"pricing"`
	// thinking levels, when reported, for later use
	ThinkingLevels []string `json:"thinking_levels"`
}

type upstreamModelCapabilities struct {
	Reasoning bool `json:"reasoning"`
}

type upstreamModelPricing struct {
	InputPerMTok       float64 `json:"input_per_mtok"`
	OutputPerMTok      float64 `json:"output_per_mtok"`
	CachedInputPerMTok float64 `json:"cached_input_per_mtok"`
	CacheWritePerMTok  float64 `json:"cache_write_per_mtok"`
}

// Upstream is one model-list endpoint to fetch: a base URL and the
// resolved header config to send with it.
type Upstream struct {
	BaseURL string
	Headers HeaderConfig
}

// FetchModelInfos fetches /v1/models once per distinct upstream base URL and
// returns entries keyed by model ID. URLs are deduplicated and trimmed so
// "http://h/v1" and "http://h/v1/" share one request; the first upstream for
// a URL provides its headers. A failing upstream is skipped, never fatal:
// the returned map just lacks its entries.
func FetchModelInfos(ctx context.Context, upstreams []Upstream) map[string]map[string]*ModelInfo {
	seen := make(map[string]bool)
	var urls []Upstream
	for _, u := range upstreams {
		u.BaseURL = strings.TrimRight(strings.TrimSpace(u.BaseURL), "/")
		if u.BaseURL == "" || seen[u.BaseURL] {
			continue
		}
		seen[u.BaseURL] = true
		urls = append(urls, u)
	}

	out := make(map[string]map[string]*ModelInfo, len(urls))
	var (
		mx sync.Mutex
		wg sync.WaitGroup
	)
	for _, u := range urls {
		wg.Add(1)
		go func(u Upstream) {
			defer wg.Done()
			infos, err := fetchUpstreamModels(ctx, u)
			if err != nil || len(infos) == 0 {
				return
			}
			mx.Lock()
			out[u.BaseURL] = infos
			mx.Unlock()
		}(u)
	}
	wg.Wait()
	return out
}

// fetchUpstreamModels gets one upstream's model list.
func fetchUpstreamModels(ctx context.Context, u Upstream) (map[string]*ModelInfo, error) {
	url := strings.TrimRight(u.BaseURL, "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: middlewareTransport{config: u.Headers, base: http.DefaultTransport},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream %s: status %s", u.BaseURL, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<22))
	if err != nil {
		return nil, err
	}
	var parsed upstreamModels
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("upstream %s: %w", u.BaseURL, err)
	}
	infos := make(map[string]*ModelInfo, len(parsed.Data))
	for _, m := range parsed.Data {
		if m.ID == "" {
			continue
		}
		infos[m.ID] = m.modelInfo()
	}
	return infos, nil
}

// modelInfo converts the decoded entry to ModelInfo, normalizing per-Mtok
// pricing to per-token.
func (m upstreamModel) modelInfo() *ModelInfo {
	meta := m.Metadata
	p := meta.Pricing
	return &ModelInfo{
		ID:                     m.ID,
		ContextWindow:          meta.ContextWindow,
		MaxOutputTokens:        meta.MaxOutputTokens,
		InputCostPerToken:      p.InputPerMTok / 1e6,
		OutputCostPerToken:     p.OutputPerMTok / 1e6,
		CacheReadCostPerToken:  p.CachedInputPerMTok / 1e6,
		CacheWriteCostPerToken: p.CacheWritePerMTok / 1e6,
		ThinkingLevels:         meta.ThinkingLevels,
		Reasoning:              meta.Capabilities.Reasoning,
	}
}

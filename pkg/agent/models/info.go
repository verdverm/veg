package models

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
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
	InputCostPerToken     float64
	OutputCostPerToken    float64
	CacheReadCostPerToken float64

	// thinking / reasoning levels, when reported
	ThinkingLevels []string

	// raw entry, for later use, keyed as the upstream reported it
	Metadata map[string]any
}

// upstreamModels is the OpenAI models.list response shape. Gateways add
// extra fields per entry; those stay in the generic map.
type upstreamModels struct {
	Data []map[string]any `json:"data"`
}

var infoClient = &http.Client{Timeout: 10 * time.Second}

// FetchModelInfos fetches /v1/models once per distinct upstream base URL and
// returns entries keyed by model ID. URLs are deduplicated and trimmed so
// "http://h/v1" and "http://h/v1/" share one request. A failing upstream is
// skipped, never fatal: the returned map just lacks its entries.
func FetchModelInfos(ctx context.Context, baseURLs []string) map[string]map[string]*ModelInfo {
	seen := make(map[string]bool)
	var urls []string
	for _, u := range baseURLs {
		u = strings.TrimRight(strings.TrimSpace(u), "/")
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		urls = append(urls, u)
	}

	out := make(map[string]map[string]*ModelInfo, len(urls))
	var (
		mx sync.Mutex
		wg sync.WaitGroup
	)
	for _, u := range urls {
		wg.Add(1)
		go func(u string) {
			defer wg.Done()
			infos, err := fetchUpstreamModels(ctx, u)
			if err != nil || len(infos) == 0 {
				return
			}
			mx.Lock()
			out[u] = infos
			mx.Unlock()
		}(u)
	}
	wg.Wait()
	return out
}

// fetchUpstreamModels gets one upstream's model list.
func fetchUpstreamModels(ctx context.Context, baseURL string) (map[string]*ModelInfo, error) {
	url := strings.TrimRight(baseURL, "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if key := strings.TrimSpace(getenv("OPENAI_API_KEY")); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := infoClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream %s: status %s", baseURL, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<22))
	if err != nil {
		return nil, err
	}
	var parsed upstreamModels
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("upstream %s: %w", baseURL, err)
	}
	infos := make(map[string]*ModelInfo, len(parsed.Data))
	for _, raw := range parsed.Data {
		info := parseModelInfo(raw)
		if info == nil || info.ID == "" {
			continue
		}
		infos[info.ID] = info
	}
	return infos, nil
}

// parseModelInfo extracts the fields veg knows how to use, keeping the whole
// entry in Metadata. Key aliases cover the common gateways (LiteLLM,
// OpenRouter, ...); unknown keys are not an error.
func parseModelInfo(raw map[string]any) *ModelInfo {
	id, _ := raw["id"].(string)
	info := &ModelInfo{
		ID:       id,
		Metadata: raw,
	}

	info.ContextWindow = firstInt64(raw,
		"context_window", "max_model_tokens", "max_input_tokens", "max_tokens",
		"context_length", "max_context_tokens",
	)
	info.MaxOutputTokens = firstInt64(raw,
		"max_output_tokens", "max_completion_tokens", "output_token_limit",
	)

	// pricing: flat per-token keys or a nested pricing/cost object
	info.InputCostPerToken = firstFloat64(raw,
		"input_cost_per_token", "input_cost_per_token_usd", "cost_per_input_token",
	)
	info.OutputCostPerToken = firstFloat64(raw,
		"output_cost_per_token", "output_cost_per_token_usd", "cost_per_output_token",
	)
	info.CacheReadCostPerToken = firstFloat64(raw,
		"cache_read_input_token_cost", "cache_read_cost_per_token",
	)
	if nested, ok := raw["pricing"].(map[string]any); ok {
		if info.InputCostPerToken == 0 {
			info.InputCostPerToken = firstFloat64(nested, "prompt", "input_cost_per_token")
		}
		if info.OutputCostPerToken == 0 {
			info.OutputCostPerToken = firstFloat64(nested, "completion", "output_cost_per_token")
		}
		if info.CacheReadCostPerToken == 0 {
			info.CacheReadCostPerToken = firstFloat64(nested, "input_cache_read", "cache_read")
		}
	} else if nested, ok := raw["cost"].(map[string]any); ok {
		if info.InputCostPerToken == 0 {
			info.InputCostPerToken = firstFloat64(nested, "input")
		}
		if info.OutputCostPerToken == 0 {
			info.OutputCostPerToken = firstFloat64(nested, "output")
		}
	}

	// thinking / reasoning levels
	info.ThinkingLevels = firstStrings(raw,
		"thinking_levels", "supported_reasoning_efforts", "reasoning_efforts", "reasoning_levels",
	)

	return info
}

func firstInt64(raw map[string]any, keys ...string) int64 {
	for _, k := range keys {
		v, ok := raw[k]
		if !ok {
			continue
		}
		switch n := v.(type) {
		case float64:
			return int64(n)
		case json.Number:
			if i, err := n.Int64(); err == nil {
				return i
			}
		case string:
			var i int64
			if _, err := fmt.Sscanf(n, "%d", &i); err == nil {
				return i
			}
		}
	}
	return 0
}

func firstFloat64(raw map[string]any, keys ...string) float64 {
	for _, k := range keys {
		v, ok := raw[k]
		if !ok {
			continue
		}
		switch n := v.(type) {
		case float64:
			return n
		case json.Number:
			if f, err := n.Float64(); err == nil {
				return f
			}
		case string:
			var f float64
			if _, err := fmt.Sscanf(n, "%g", &f); err == nil {
				return f
			}
		}
	}
	return 0
}

func firstStrings(raw map[string]any, keys ...string) []string {
	for _, k := range keys {
		v, ok := raw[k]
		if !ok {
			continue
		}
		switch l := v.(type) {
		case []any:
			out := make([]string, 0, len(l))
			for _, e := range l {
				if s, ok := e.(string); ok && s != "" {
					out = append(out, s)
				}
			}
			if len(out) > 0 {
				return out
			}
		case string:
			if l != "" {
				return []string{l}
			}
		}
	}
	return nil
}

func getenv(key string) string { return os.Getenv(key) }

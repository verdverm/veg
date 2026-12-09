package fusion

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/verdverm/veg/pkg/web"
)

// Config controls multi-provider search fusion.
type Config struct {
	Dedup string // "heuristic", "none"
}

// Result is the output of a fused multi-provider search.
type Result struct {
	Results  []web.SearchResult
	Costs    []web.CostSummary
	Raw      map[string][]web.SearchResult // per-provider raw results (before dedup)
	Failures map[string]string             // provider name to error string
}

// Run executes a multi-provider search with parallel fan-out and dedup.
func Run(ctx context.Context, query string, providers []web.SearchProvider, opts web.SearchOptions, cfg Config) (*Result, error) {
	allResults, rawResults, failures, err := MultiSearch(ctx, query, providers, opts)
	if err != nil {
		return nil, err
	}

	deduped, err := Dedup(ctx, allResults, cfg)
	if err != nil {
		return nil, err
	}

	sort.Slice(deduped, func(i, j int) bool {
		return deduped[i].Score > deduped[j].Score
	})

	var costs []web.CostSummary
	seen := make(map[string]bool)
	for _, r := range deduped {
		if r.Cost != nil && !seen[r.Cost.Provider] {
			seen[r.Cost.Provider] = true
			costs = append(costs, *r.Cost)
		}
	}

	return &Result{
		Results:  deduped,
		Costs:    costs,
		Raw:      rawResults,
		Failures: failures,
	}, nil
}

// MultiSearch fans out a query to multiple providers in parallel and collects all results.
// Each result is tagged with its provider name in Extra["_provider"].
// Partial failures are tolerated: if some providers fail, results from successful
// providers are still returned. An error is returned only if all providers fail.
// rawResults is a map of provider name to raw []SearchResult (before dedup).
// failures is a map of provider name to error string for providers that failed.
func MultiSearch(ctx context.Context, query string, providers []web.SearchProvider, opts web.SearchOptions) ([]web.SearchResult, map[string][]web.SearchResult, map[string]string, error) {
	if len(providers) == 0 {
		return nil, nil, nil, fmt.Errorf("no providers configured")
	}

	type providerResult struct {
		name    string
		results []web.SearchResult
		err     error
	}

	numProviders := len(providers)
	resultCh := make(chan providerResult, numProviders)

	for _, p := range providers {
		go func(pr web.SearchProvider) {
			results, err := pr.Search(ctx, opts)
			name := providerName(pr)
			resultCh <- providerResult{name: name, results: results, err: err}
		}(p)
	}

	var all []web.SearchResult
	rawResults := make(map[string][]web.SearchResult)
	failures := make(map[string]string)

	for i := 0; i < numProviders; i++ {
		res := <-resultCh
		if res.err != nil {
			failures[res.name] = res.err.Error()
			continue
		}
		raw := make([]web.SearchResult, len(res.results))
		for i, r := range res.results {
			if r.Extra == nil {
				r.Extra = make(map[string]any)
			}
			r.Extra["_provider"] = res.name
			raw[i] = r
			all = append(all, r)
		}
		rawResults[res.name] = raw
	}

	if len(all) == 0 {
		if len(failures) > 0 {
			errs := make([]string, 0, len(failures))
			for name, msg := range failures {
				errs = append(errs, fmt.Sprintf("%s: %s", name, msg))
			}
			return nil, rawResults, failures, fmt.Errorf("all providers failed: %s", strings.Join(errs, "; "))
		}
		return nil, rawResults, failures, fmt.Errorf("no results from any provider")
	}

	return all, rawResults, failures, nil
}

// Dedup removes duplicate results based on the configured method.
func Dedup(ctx context.Context, results []web.SearchResult, cfg Config) ([]web.SearchResult, error) {
	switch cfg.Dedup {
	case "none":
		return results, nil
	default:
		return dedupHeuristic(results), nil
	}
}

func dedupHeuristic(results []web.SearchResult) []web.SearchResult {
	seen := make(map[string]int)
	out := make([]web.SearchResult, 0, len(results))
	for _, r := range results {
		key := strings.TrimRight(r.URL, "/")
		key = strings.ToLower(key)
		if key == "" {
			key = strings.ToLower(strings.TrimSpace(r.Title))
		}
		if key == "" {
			out = append(out, r)
			continue
		}
		if idx, exists := seen[key]; exists && idx < len(out) {
			if r.Score > out[idx].Score {
				if r.Content == "" {
					r.Content = out[idx].Content
				}
				out[idx] = r
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, r)
	}
	return out
}

func providerName(sp web.SearchProvider) string {
	if named, ok := sp.(interface{ Name() string }); ok {
		return named.Name()
	}
	return fmt.Sprintf("%T", sp)
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

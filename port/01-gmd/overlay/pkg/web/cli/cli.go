// Package cli adapts flagpole values and environment configuration into
// the mechanical web operations (search, fetch, crawl) exposed by
// `veg web`. It is the CLI-facing half of pkg/web: providers, fusion, and
// persistence live in the sibling packages; this one only resolves providers
// and renders output.
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/verdverm/veg/pkg/config"
	"github.com/verdverm/veg/pkg/web"
	"github.com/verdverm/veg/pkg/web/builders"
	"github.com/verdverm/veg/pkg/web/fusion"
	"github.com/verdverm/veg/pkg/web/persist"
)

// Settings is the resolved web configuration for a command invocation. It is
// built from config.Veg.Web, which decodes the project CUE `web` field
// (schemas/web.#Web in .veg) over the built-in defaults. Credentials left empty
// in the config fall back to the provider-standard environment variables
// (EXA_API_KEY, TAVILY_API_KEY, SEARXNG_BASE_URL, CLOUDFLARE_API_KEY,
// CLOUDFLARE_ACCOUNT_ID). Persistence defaults to .veg/web, a non-reserved veg
// location (the plan's §3.4 decision; Typesense stays authoritative for index
// data).
type Settings struct {
	Group               string
	Groups              map[string]Group
	EXAAPIKey           string
	TavilyAPIKey        string
	SearXNGBaseURL      string
	SearXNGEngines      string
	CloudflareAPIKey    string
	CloudflareAccountID string

	Dedup              string
	PersistenceEnabled bool
	PersistenceDir     string
}

// Group maps a preset name to search/browser provider selections.
type Group struct {
	Search  []string
	Browser string
}

// LoadSettings builds Settings from the decoded veg web config. The config
// values come from the CUE `web` field; empty credentials fall back to the
// provider-standard environment variables.
func LoadSettings() *Settings {
	w := config.Veg.Web

	groups := make(map[string]Group, len(w.Groups))
	for name, g := range w.Groups {
		groups[name] = Group{Search: g.Search, Browser: g.Browser}
	}

	pick := func(cfg, env string) string {
		if cfg != "" {
			return cfg
		}
		return os.Getenv(env)
	}

	return &Settings{
		Group:               w.Group,
		Groups:              groups,
		EXAAPIKey:           pick(w.Exa.APIKey, "EXA_API_KEY"),
		TavilyAPIKey:        pick(w.Tavily.APIKey, "TAVILY_API_KEY"),
		SearXNGBaseURL:      pick(w.Searxng.BaseURL, "SEARXNG_BASE_URL"),
		SearXNGEngines:      w.Searxng.Engines,
		CloudflareAPIKey:    pick(w.Cloudflare.APIKey, "CLOUDFLARE_API_KEY"),
		CloudflareAccountID: pick(w.Cloudflare.AccountID, "CLOUDFLARE_ACCOUNT_ID"),

		Dedup:              w.Search.Dedup,
		PersistenceEnabled: w.Persistence.Enabled,
		PersistenceDir:     w.Persistence.Dir,
	}
}

// Flags holds the shared `veg web` persistent-flag values.
type Flags struct {
	ProviderGroup   string
	SearchProvider  string
	BrowserProvider string
	NoPersist       bool
	PersistDir      string
	Caller          string
}

// SearchParams carries `veg web search` flag values.
type SearchParams struct {
	Query             string
	Limit             int
	Type              string
	Text              bool
	Highlights        bool
	MaxChars          int
	JSON              bool
	NoAutoprompt      bool
	Domains           []string
	ExcludeDomains    []string
	DateStart         string
	DateEnd           string
	AdditionalQueries []string
	Category          string
	Dedup             string
}

// FetchParams carries `veg web fetch` flag values.
type FetchParams struct {
	URLs     []string
	Format   string
	MaxChars int
	Output   string
	Outdir   string
	JSON     bool
	MaxAge   int
}

// CrawlParams carries `veg web crawl` flag values.
type CrawlParams struct {
	StartURL   string
	Depth      int
	MaxPages   int
	SameDomain bool
	Include    string
	Exclude    string
	JSON       bool
}

func (s *Settings) activeGroup() string {
	if s.Group != "" {
		return s.Group
	}
	return "default"
}

// resolveSearchProviderNames applies the flag override, then the active
// group, then the default (exa) — the upstream resolution order.
func (s *Settings) resolveSearchProviderNames(override string) []string {
	if override != "" {
		parts := strings.Split(override, ",")
		var names []string
		for _, p := range parts {
			if p = strings.TrimSpace(p); p != "" {
				names = append(names, p)
			}
		}
		if len(names) > 0 {
			return names
		}
	}
	if g, ok := s.Groups[s.activeGroup()]; ok && len(g.Search) > 0 {
		return g.Search
	}
	return []string{"exa"}
}

func (s *Settings) resolveBrowserProviderName(override string) string {
	if override != "" {
		return override
	}
	if g, ok := s.Groups[s.activeGroup()]; ok && g.Browser != "" {
		return g.Browser
	}
	return "exa"
}

func (s *Settings) providerConfig(name string) web.ProviderConfig {
	pc := web.ProviderConfig{
		Name:  name,
		Extra: make(map[string]any),
	}
	switch name {
	case "exa":
		pc.Extra["api_key"] = s.EXAAPIKey
	case "tavily":
		pc.Extra["api_key"] = s.TavilyAPIKey
	case "searxng":
		pc.Extra["base_url"] = s.SearXNGBaseURL
		pc.Extra["engines"] = s.SearXNGEngines
	case "cloudflare":
		pc.Extra["api_key"] = s.CloudflareAPIKey
		pc.Extra["account_id"] = s.CloudflareAccountID
	}
	return pc
}

func (s *Settings) resolveSearchProviders(override string) ([]web.SearchProvider, error) {
	reg := builders.DefaultRegistry()
	names := s.resolveSearchProviderNames(override)
	if len(names) == 0 {
		return nil, fmt.Errorf("no search providers configured")
	}
	seen := make(map[string]bool)
	providers := make([]web.SearchProvider, 0, len(names))
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		got, err := reg.Resolve("search", name, s.providerConfig(name))
		if err != nil {
			return nil, err
		}
		sp, ok := got.(web.SearchProvider)
		if !ok {
			return nil, fmt.Errorf("provider %q does not implement SearchProvider", name)
		}
		providers = append(providers, sp)
	}
	return providers, nil
}

func (s *Settings) resolveBrowserProvider(override string) (web.BrowserProvider, error) {
	reg := builders.DefaultRegistry()
	name := s.resolveBrowserProviderName(override)
	got, err := reg.Resolve("browser", name, s.providerConfig(name))
	if err != nil {
		return nil, err
	}
	bp, ok := got.(web.BrowserProvider)
	if !ok {
		return nil, fmt.Errorf("provider %q does not implement BrowserProvider", name)
	}
	return bp, nil
}

func (s *Settings) persistDir(flagDir string) string {
	dir := s.PersistenceDir
	if flagDir != "" {
		dir = flagDir
	}
	if !filepath.IsAbs(dir) {
		if cwd, err := os.Getwd(); err == nil {
			dir = filepath.Join(cwd, dir)
		}
	}
	return dir
}

func (s *Settings) maybePersist(fl Flags, save func(dir string) error) {
	if fl.NoPersist || !s.PersistenceEnabled {
		return
	}
	if err := save(s.persistDir(fl.PersistDir)); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: persist failed: %v\n", err)
	}
}

func callerName(fl Flags) string {
	if fl.Caller == "" {
		return "human"
	}
	return fl.Caller
}

// Search runs `veg web search`.
func Search(ctx context.Context, out, errOut io.Writer, s *Settings, fl Flags, p SearchParams) error {
	providers, err := s.resolveSearchProviders(fl.SearchProvider)
	if err != nil {
		return err
	}

	// The flag overrides the configured web.search.dedup; both default to
	// heuristic when unset.
	if p.Dedup == "" {
		p.Dedup = s.Dedup
	}
	if p.Dedup == "" {
		p.Dedup = "heuristic"
	}

	extra := map[string]any{
		"search_type":     p.Type,
		"use_autoprompt":  !p.NoAutoprompt,
		"category":        p.Category,
		"with_text":       p.Text,
		"with_highlights": p.Highlights,
		"max_chars":       p.MaxChars,
	}
	if p.DateStart != "" {
		extra["start_published_date"] = p.DateStart
	}
	if p.DateEnd != "" {
		extra["end_published_date"] = p.DateEnd
	}
	if len(p.AdditionalQueries) > 0 {
		extra["additional_queries"] = p.AdditionalQueries
	}

	opts := web.SearchOptions{
		Query:          p.Query,
		NumResults:     p.Limit,
		IncludeDomains: p.Domains,
		ExcludeDomains: p.ExcludeDomains,
		Extra:          extra,
	}

	result, err := fusion.Run(ctx, p.Query, providers, opts, fusion.Config{Dedup: p.Dedup})
	if err != nil {
		return fmt.Errorf("searching: %w", err)
	}

	s.maybePersist(fl, func(dir string) error {
		meta := persist.Metadata{
			Caller:    callerName(fl),
			Providers: s.resolveSearchProviderNames(fl.SearchProvider),
			Flags: map[string]any{
				"dedup":             p.Dedup,
				"limit":             float64(p.Limit),
				"text":              p.Text,
				"type":              p.Type,
				"highlights":        p.Highlights,
				"maxChars":          float64(p.MaxChars),
				"noAutoprompt":      p.NoAutoprompt,
				"domains":           p.Domains,
				"excludeDomains":    p.ExcludeDomains,
				"dateStart":         p.DateStart,
				"dateEnd":           p.DateEnd,
				"additionalQueries": p.AdditionalQueries,
				"category":          p.Category,
				"json":              p.JSON,
			},
		}
		return persist.Search(dir, p.Query, result, result.Raw, meta)
	})

	if p.JSON {
		data, _ := json.MarshalIndent(result, "", "  ")
		fmt.Fprintln(out, string(data))
		printCosts(errOut, result.Costs)
		return nil
	}

	for i, r := range result.Results {
		fmt.Fprintf(out, "%d. %s\n", i+1, r.Title)
		fmt.Fprintf(out, "   %s\n", r.URL)

		if provider, ok := r.Extra["_provider"].(string); ok {
			fmt.Fprintf(out, "   Provider: %s\n", provider)
		}
		if author, ok := r.Extra["author"].(string); ok && author != "" {
			fmt.Fprintf(out, "   Author: %s\n", author)
		}
		if date, ok := r.Extra["published_date"].(string); ok && date != "" {
			fmt.Fprintf(out, "   Date: %s\n", date)
		}
		if r.Score > 0 {
			fmt.Fprintf(out, "   Score: %.4f\n", r.Score)
		}

		if r.Content != "" {
			fmt.Fprintf(out, "\n%s\n", r.Content)
		}
		if highlights, ok := r.Extra["highlights"].([]string); ok && len(highlights) > 0 {
			fmt.Fprintln(out, "   Highlights:")
			for _, h := range highlights {
				fmt.Fprintf(out, "     - %s\n", h)
			}
		}

		if i < len(result.Results)-1 {
			fmt.Fprintln(out)
		}
	}

	printCosts(errOut, result.Costs)
	return nil
}

// Fetch runs `veg web fetch`.
func Fetch(ctx context.Context, out, errOut io.Writer, s *Settings, fl Flags, p FetchParams) error {
	bp, err := s.resolveBrowserProvider(fl.BrowserProvider)
	if err != nil {
		return err
	}

	for _, urlStr := range p.URLs {
		contentOpts := &web.GetContentOptions{
			Format:   p.Format,
			MaxChars: p.MaxChars,
		}
		if p.MaxAge > 0 {
			contentOpts.Extra = map[string]any{"max_age_hours": p.MaxAge}
		}

		result, err := bp.GetContent(ctx, urlStr, contentOpts)
		if err != nil {
			return fmt.Errorf("fetching %s: %w", urlStr, err)
		}

		s.maybePersist(fl, func(dir string) error {
			meta := persist.Metadata{
				Caller: callerName(fl),
				URL:    urlStr,
				Flags: map[string]any{
					"format":   p.Format,
					"maxChars": float64(p.MaxChars),
					"maxAge":   float64(p.MaxAge),
					"json":     p.JSON,
					"output":   p.Output,
					"outdir":   p.Outdir,
				},
			}
			return persist.Fetch(dir, urlStr, result, meta)
		})

		if p.JSON {
			data, _ := json.MarshalIndent(result, "", "  ")
			fmt.Fprintln(out, string(data))
			printCost(errOut, result.Cost)
			continue
		}

		if result.Content == "" {
			fmt.Fprintf(errOut, "Warning: no content returned for %s\n", urlStr)
			continue
		}

		title := urlStr
		if t, ok := result.Extra["title"].(string); ok && t != "" {
			title = t
		}

		switch p.Output {
		case "file":
			if err := os.MkdirAll(p.Outdir, 0o755); err != nil {
				return fmt.Errorf("creating output directory: %w", err)
			}
			filename := web.Sluggify(title)
			if filename == "" {
				filename = "page"
			}
			ext := ".md"
			if p.Format == "text" {
				ext = ".txt"
			}
			outPath := filepath.Join(p.Outdir, filename+ext)
			if err := os.WriteFile(outPath, []byte(result.Content), 0o644); err != nil {
				return fmt.Errorf("writing %s: %w", outPath, err)
			}
			fmt.Fprintf(out, "Wrote: %s\n", outPath)
		default:
			if len(p.URLs) > 1 {
				fmt.Fprintf(out, "=== %s ===\n", title)
			}
			fmt.Fprintln(out, result.Content)
		}

		printCost(errOut, result.Cost)
	}

	return nil
}

// Crawl runs `veg web crawl`.
func Crawl(ctx context.Context, out, errOut io.Writer, s *Settings, fl Flags, p CrawlParams) error {
	bp, err := s.resolveBrowserProvider(fl.BrowserProvider)
	if err != nil {
		return err
	}

	caps := bp.Capabilities()
	if !caps.Crawl {
		return fmt.Errorf("crawl not supported by the configured browser provider")
	}

	crawlOpts := &web.CrawlOptions{
		MaxDepth:       p.Depth,
		MaxPages:       p.MaxPages,
		SameDomain:     p.SameDomain,
		IncludePattern: p.Include,
		ExcludePattern: p.Exclude,
	}

	pages, err := bp.Crawl(ctx, p.StartURL, crawlOpts)
	if err != nil {
		return fmt.Errorf("crawling: %w", err)
	}

	s.maybePersist(fl, func(dir string) error {
		meta := persist.Metadata{
			Caller:   callerName(fl),
			StartURL: p.StartURL,
			Flags: map[string]any{
				"depth":      float64(p.Depth),
				"maxPages":   float64(p.MaxPages),
				"sameDomain": p.SameDomain,
				"include":    p.Include,
				"exclude":    p.Exclude,
				"json":       p.JSON,
			},
		}
		return persist.Crawl(dir, p.StartURL, pages, meta)
	})

	if p.JSON {
		data, _ := json.MarshalIndent(pages, "", "  ")
		fmt.Fprintln(out, string(data))
		return nil
	}

	if len(pages) == 0 {
		fmt.Fprintln(out, "No pages found.")
		return nil
	}

	fmt.Fprintf(out, "Crawled %d pages:\n\n", len(pages))
	for i, page := range pages {
		fmt.Fprintf(out, "%d. %s\n", i+1, page.URL)
		if page.Title != "" {
			fmt.Fprintf(out, "   Title: %s\n", page.Title)
		}
		fmt.Fprintf(out, "   Depth: %d\n", page.Depth)
		if page.Error != "" {
			fmt.Fprintf(out, "   Error: %s\n", page.Error)
		}
		if page.Content != "" {
			truncated := page.Content
			if len(truncated) > 500 {
				truncated = truncated[:500] + "..."
			}
			fmt.Fprintf(out, "   Content: %s\n", truncated)
		}
		fmt.Fprintln(out)
	}

	return nil
}

func printCost(errOut io.Writer, cost *web.CostSummary) {
	if cost == nil {
		fmt.Fprintf(errOut, "\nCost: unavailable\n")
		return
	}
	fmt.Fprintf(errOut, "\nCost: $%.6f %s (%s)\n", cost.Cost, cost.Unit, cost.Provider)
}

func printCosts(errOut io.Writer, costs []web.CostSummary) {
	for i := range costs {
		printCost(errOut, &costs[i])
	}
}

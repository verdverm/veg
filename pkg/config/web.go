package config

// Web is the resolved `veg web` configuration. It is decoded from the CUE
// `web` field (schemas/web.#Web, written in .veg/gmd.cue), the same way the TUI
// theme is: every command that loads the core runtime gets these values.
//
// Provider credentials are optional here. When a field is empty the provider
// falls back to its standard environment variable (EXA_API_KEY, TAVILY_API_KEY,
// SEARXNG_BASE_URL, CLOUDFLARE_API_KEY, CLOUDFLARE_ACCOUNT_ID).
type Web struct {
	Group  string              `json:"group"`
	Groups map[string]WebGroup `json:"groups"`

	Exa        WebExa        `json:"exa"`
	Tavily     WebTavily     `json:"tavily"`
	Searxng    WebSearxng    `json:"searxng"`
	Local      WebLocal      `json:"local"`
	Cloudflare WebCloudflare `json:"cloudflare"`

	Search      WebSearch      `json:"search"`
	Persistence WebPersistence `json:"persistence"`
}

// WebGroup names a set of search providers and a browser provider.
type WebGroup struct {
	Search  []string `json:"search"`
	Browser string   `json:"browser"`
}

type WebExa struct {
	APIKey string `json:"api_key"`
}

type WebTavily struct {
	APIKey string `json:"api_key"`
}

type WebSearxng struct {
	BaseURL string `json:"base_url"`
	Engines string `json:"engines"`
}

type WebCloudflare struct {
	APIKey    string `json:"api_key"`
	AccountID string `json:"account_id"`
}

// WebLocal holds the browser-provider settings for the placeholder local
// provider. They are carried for configuration parity only; the local browser
// provider is not implemented.
type WebLocal struct {
	ChromiumPath         string `json:"chromium_path"`
	NoBrowser            bool   `json:"no_browser"`
	HTMLMaxSize          int    `json:"html_max_size"`
	CrawlDelayMs         int    `json:"crawl_delay_ms"`
	MaxConcurrentDomains int    `json:"max_concurrent_domains"`
	MaxPagesPerDomain    int    `json:"max_pages_per_domain"`
	CacheEnabled         bool   `json:"cache_enabled"`
	CacheDir             string `json:"cache_dir"`
	CacheMaxSize         int    `json:"cache_max_size"`
	CacheTTL             string `json:"cache_ttl"`
}

type WebSearch struct {
	// Dedup is the result dedup method: heuristic or none.
	Dedup string `json:"dedup"`
}

type WebPersistence struct {
	Enabled bool   `json:"enabled"`
	Dir     string `json:"dir"`
}

// DefaultWeb is the built-in web configuration, matching the defaults written
// in schemas/web.#Web. A project only writes the fields it wants to change.
func DefaultWeb() Web {
	return Web{
		Group: "default",
		Local: WebLocal{
			HTMLMaxSize:          10485760,
			CrawlDelayMs:         1000,
			MaxConcurrentDomains: 2,
			MaxPagesPerDomain:    200,
			CacheDir:             "~/.cache/veg/web",
			CacheMaxSize:         536870912,
			CacheTTL:             "24h",
		},
		Search:      WebSearch{Dedup: "heuristic"},
		Persistence: WebPersistence{Enabled: true, Dir: ".veg/web"},
	}
}

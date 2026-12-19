package config

// Project configuration, ported from gmd's .gmd/config.cue.

collections: docs: {
	context: "Project documentation"
	path:    "docs"
	patterns: ["**/*.md"]
	ignore: [
		"working/**",
	]

	// Optional: define frontmatter fields to index for faceted search/filtering.
	// Fields must match YAML frontmatter keys in your markdown files.
	// Supported types: string, string[], int32, float, bool
	// fields: {
	// 	tags:  { type: "string[]", facet: true }
	// 	author: { type: "string", facet: true }
	// 	rating: { type: "float", sort: true }
	// }
}

collections: agentsmd: {
	context: "Project AGENTS.md"
	path:    "."
	patterns: ["**/AGENTS.md"]
	ignore: [
		".extern/**",
		".veg/**",
		"pkg/agentsmd/content/**",
		"pkg/wiki/skills/**",
	]
}

// Web search/fetch/crawl provider configuration.
web: {
	group?: string | *"default"
	groups?: [string]: {
		search?:  [...string]
		browser?: string
	}

	// Provider config. Credentials are resolved from the standard env vars
	// (EXA_API_KEY, TAVILY_API_KEY, SEARXNG_BASE_URL, CLOUDFLARE_API_KEY,
	// CLOUDFLARE_ACCOUNT_ID); never write secrets here.
	exa: {
		api_key: string | *"" // from EXA_API_KEY
	}
	tavily: {
		api_key: string | *"" // from TAVILY_API_KEY
	}
	searxng: {
		base_url: string | *"" // from SEARXNG_BASE_URL
		engines?: string | *"" // comma-separated engine list (e.g. "google,bing")
	}
	local: {
		chromium_path?:          string | *""
		no_browser?:             bool   | *false
		html_max_size?:          int    | *10485760
		crawl_delay_ms?:         int    | *1000
		max_concurrent_domains?: int    | *2
		max_pages_per_domain?:   int    | *200
		cache_enabled?:          bool   | *false
		cache_dir?:              string | *"~/.cache/veg/web"
		cache_max_size?:         int    | *536870912
		cache_ttl?:              string | *"24h"
	}
	cloudflare: {
		api_key:    string | *"" // from CLOUDFLARE_API_KEY
		account_id: string | *"" // from CLOUDFLARE_ACCOUNT_ID
	}

	search: {
		dedup:      string | *"heuristic"
		synthesize: bool | *false
	}
	persistence: {
		enabled: bool   | *true
		dir:     string | *".veg/web"
	}
}

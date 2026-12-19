package web

import (
	"github.com/verdverm/veg/schemas"
)

// #Web configures the `veg web search|fetch|crawl` commands. It is written as
// the `web` value of the project configuration (`.veg/gmd.cue`) and decoded
// into pkg/config.Web by the runtime.
#Web: {
	schemas.Veg // needed for references

	#veg: web: root: true

	// provider group preset to use
	group?: string | *"default"

	// named groups of provider selections
	groups?: [string]: #Group

	// Provider config. Credentials are resolved from the provider-standard env
	// vars (EXA_API_KEY, TAVILY_API_KEY, SEARXNG_BASE_URL, CLOUDFLARE_API_KEY,
	// CLOUDFLARE_ACCOUNT_ID); a non-empty value here takes precedence.
	// Never write secrets here.
	exa: {
		api_key: string | *""
	}
	tavily: {
		api_key: string | *""
	}
	searxng: {
		base_url: string | *""
		engines?: string | *"" // comma-separated engine list (e.g. "google,bing")
	}
	local: {
		chromium_path?:          string | *""
		no_browser?:             bool | *false
		html_max_size?:          int | *10485760
		crawl_delay_ms?:         int | *1000
		max_concurrent_domains?: int | *2
		max_pages_per_domain?:   int | *200
		cache_enabled?:          bool | *false
		cache_dir?:              string | *"~/.cache/veg/web"
		cache_max_size?:         int | *536870912
		cache_ttl?:              string | *"24h"
	}
	cloudflare: {
		api_key:    string | *""
		account_id: string | *""
	}

	search: {
		// result dedup: heuristic | none
		dedup: string | *"heuristic"
	}
	persistence: {
		enabled: bool | *true
		dir:     string | *".veg/web"
	}
}

// #Group names a set of search providers and a browser provider.
#Group: {
	search?:  [...string]
	browser?: string
}

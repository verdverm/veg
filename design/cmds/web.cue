package cmds

import "github.com/verdverm/veg/catalogs/gen/cli/schema"

WebCommand: schema.Command & {
	Name:  "web"
	Usage: "web"
	Short: "search, fetch, and crawl web content"
	Long:  "Search, fetch, and crawl web content through configured providers."

	OmitRun: true

	Pflags: [...schema.Flag] & [{
		Name:    "ProviderGroup"
		Long:    "provider-group"
		Short:   ""
		Type:    "string"
		Default: "\"\""
		Help:    "provider group preset (overrides configured group)"
	}, {
		Name:    "SearchProvider"
		Long:    "search-provider"
		Short:   ""
		Type:    "string"
		Default: "\"\""
		Help:    "search provider override, comma-separated (exa, tavily, searxng)"
	}, {
		Name:    "BrowserProvider"
		Long:    "browser-provider"
		Short:   ""
		Type:    "string"
		Default: "\"\""
		Help:    "browser provider override (exa, cloudflare, local)"
	}, {
		Name:    "NoPersist"
		Long:    "no-persist"
		Short:   ""
		Type:    "bool"
		Default: "false"
		Help:    "skip persisting results to disk"
	}, {
		Name:    "PersistDir"
		Long:    "persist-dir"
		Short:   ""
		Type:    "string"
		Default: "\"\""
		Help:    "override persistence directory"
	}, {
		Name:    "Caller"
		Long:    "caller"
		Short:   ""
		Type:    "string"
		Default: "\"human\""
		Help:    "caller identifier for attribution"
	}]

	Commands: [{
		Name:  "search"
		Usage: "search <query>"
		Short: "search configured web providers"
		Long:  "Search the web across multiple providers in parallel. Results are merged and deterministically deduplicated."

		Imports: [{As: "libwebcmd", Path: "github.com/verdverm/veg/pkg/web/cmd"}]
		Body:    "err = libwebcmd.Search(args, flags.RootPflags, flags.WebPflags, flags.Web__SearchFlags)"

		Flags: [...schema.Flag] & [{
			Name:    "Limit"
			Long:    "limit"
			Short:   "n"
			Type:    "int"
			Default: "10"
			Help:    "max results per provider"
		}, {
			Name:    "Type"
			Long:    "type"
			Short:   ""
			Type:    "string"
			Default: "\"auto\""
			Help:    "search type: auto, fast, instant, deep-lite, deep, deep-reasoning"
		}, {
			Name:    "Text"
			Long:    "text"
			Short:   ""
			Type:    "bool"
			Default: "false"
			Help:    "return full text content"
		}, {
			Name:    "Highlights"
			Long:    "highlights"
			Short:   ""
			Type:    "bool"
			Default: "false"
			Help:    "return highlights only"
		}, {
			Name:    "MaxChars"
			Long:    "max-chars"
			Short:   ""
			Type:    "int"
			Default: "50000"
			Help:    "max characters when --text"
		}, {
			Name:    "JSON"
			Long:    "json"
			Short:   ""
			Type:    "bool"
			Default: "false"
			Help:    "output raw JSON"
		}, {
			Name:    "NoAutoprompt"
			Long:    "no-autoprompt"
			Short:   ""
			Type:    "bool"
			Default: "false"
			Help:    "disable EXA autoprompt"
		}, {
			Name:    "Domains"
			Long:    "domain"
			Short:   ""
			Type:    "[]string"
			Default: ""
			Help:    "require results from domain (repeatable)"
		}, {
			Name:    "ExcludeDomains"
			Long:    "exclude-domain"
			Short:   ""
			Type:    "[]string"
			Default: ""
			Help:    "exclude domain (repeatable)"
		}, {
			Name:    "DateStart"
			Long:    "date-start"
			Short:   ""
			Type:    "string"
			Default: "\"\""
			Help:    "filter by publish date start (ISO 8601)"
		}, {
			Name:    "DateEnd"
			Long:    "date-end"
			Short:   ""
			Type:    "string"
			Default: "\"\""
			Help:    "filter by publish date end (ISO 8601)"
		}, {
			Name:    "AdditionalQueries"
			Long:    "additional-queries"
			Short:   ""
			Type:    "[]string"
			Default: ""
			Help:    "additional queries to expand search (repeatable)"
		}, {
			Name:    "Category"
			Long:    "category"
			Short:   ""
			Type:    "string"
			Default: "\"\""
			Help:    "filter by category"
		}, {
			Name:    "Dedup"
			Long:    "dedup"
			Short:   ""
			Type:    "string"
			Default: "\"\""
			Help:    "dedup method: heuristic, none (default from web.search.dedup config)"
		}]
	}, {
		Name:  "fetch"
		Usage: "fetch <url> [url2 ...]"
		Short: "fetch a web page"
		Long:  "Fetch clean, readable content from one or more URLs through the configured browser provider."

		Imports: [{As: "libwebcmd", Path: "github.com/verdverm/veg/pkg/web/cmd"}]
		Body:    "err = libwebcmd.Fetch(args, flags.RootPflags, flags.WebPflags, flags.Web__FetchFlags)"

		Flags: [...schema.Flag] & [{
			Name:    "Format"
			Long:    "format"
			Short:   ""
			Type:    "string"
			Default: "\"markdown\""
			Help:    "output format: text or markdown"
		}, {
			Name:    "MaxChars"
			Long:    "max-chars"
			Short:   ""
			Type:    "int"
			Default: "5000"
			Help:    "max characters per page"
		}, {
			Name:    "Output"
			Long:    "output"
			Short:   ""
			Type:    "string"
			Default: "\"stdout\""
			Help:    "write to stdout or file(s)"
		}, {
			Name:    "Outdir"
			Long:    "outdir"
			Short:   "o"
			Type:    "string"
			Default: "\".\""
			Help:    "output directory for --output file"
		}, {
			Name:    "JSON"
			Long:    "json"
			Short:   ""
			Type:    "bool"
			Default: "false"
			Help:    "output raw JSON"
		}, {
			Name:    "MaxAge"
			Long:    "max-age"
			Short:   ""
			Type:    "int"
			Default: "0"
			Help:    "max age in hours for cached content"
		}]
	}, {
		Name:  "crawl"
		Usage: "crawl <url>"
		Short: "crawl a web site and persist the results"
		Long:  "Crawl a site starting from a seed URL. Discovers links and retrieves content recursively, bounded by depth and page count. Requires a browser provider that supports Crawl (Cloudflare)."

		Imports: [{As: "libwebcmd", Path: "github.com/verdverm/veg/pkg/web/cmd"}]
		Body:    "err = libwebcmd.Crawl(args, flags.RootPflags, flags.WebPflags, flags.Web__CrawlFlags)"

		Flags: [...schema.Flag] & [{
			Name:    "Depth"
			Long:    "depth"
			Short:   ""
			Type:    "int"
			Default: "2"
			Help:    "maximum crawl depth"
		}, {
			Name:    "MaxPages"
			Long:    "max-pages"
			Short:   ""
			Type:    "int"
			Default: "20"
			Help:    "maximum pages to fetch"
		}, {
			Name:    "SameDomain"
			Long:    "same-domain"
			Short:   ""
			Type:    "bool"
			Default: "true"
			Help:    "stay within the starting domain"
		}, {
			Name:    "Include"
			Long:    "include"
			Short:   ""
			Type:    "string"
			Default: "\"\""
			Help:    "URL pattern to include"
		}, {
			Name:    "Exclude"
			Long:    "exclude"
			Short:   ""
			Type:    "string"
			Default: "\"\""
			Help:    "URL pattern to exclude"
		}, {
			Name:    "JSON"
			Long:    "json"
			Short:   ""
			Type:    "bool"
			Default: "false"
			Help:    "output raw JSON"
		}]
	}]
}

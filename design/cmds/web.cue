package cmds

import "github.com/verdverm/veg/catalogs/gen/cli/schema"

WebCommand: schema.Command & {
	Name:  "web"
	Usage: "web"
	Short: "search, fetch, and crawl web content"
	Long:  "Search, fetch, and crawl web content through configured providers."

	OmitRun: true

	Commands: [{
		Name:  "search"
		Usage: "search <query>"
		Short: "search configured web providers"
		Long:  Short
	}, {
		Name:  "fetch"
		Usage: "fetch <url> [url2 ...]"
		Short: "fetch a web page"
		Long:  Short
	}, {
		Name:  "crawl"
		Usage: "crawl"
		Short: "crawl a web site and persist the results"
		Long:  Short
	}]
}

package cmdweb

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/flags"
	weblib "github.com/verdverm/veg/pkg/web/cli"
)

var crawlLong = `Crawl a site starting from a seed URL. Discovers links and retrieves content recursively, bounded by depth and page count. Requires a browser provider that supports Crawl (Cloudflare).`

func init() {

	flags.SetupWeb__CrawlFlags(CrawlCmd.Flags(), &(flags.Web__CrawlFlags))

}

func CrawlRun(args []string) (err error) {

	if len(args) != 1 {
		return fmt.Errorf("crawl requires exactly one URL argument")
	}

	settings := weblib.LoadSettings()
	fl := weblib.Flags{
		ProviderGroup:   flags.WebPflags.ProviderGroup,
		SearchProvider:  flags.WebPflags.SearchProvider,
		BrowserProvider: flags.WebPflags.BrowserProvider,
		NoPersist:       flags.WebPflags.NoPersist,
		PersistDir:      flags.WebPflags.PersistDir,
		Caller:          flags.WebPflags.Caller,
	}
	params := weblib.CrawlParams{
		StartURL:   args[0],
		Depth:      flags.Web__CrawlFlags.Depth,
		MaxPages:   flags.Web__CrawlFlags.MaxPages,
		SameDomain: flags.Web__CrawlFlags.SameDomain,
		Include:    flags.Web__CrawlFlags.Include,
		Exclude:    flags.Web__CrawlFlags.Exclude,
		JSON:       flags.Web__CrawlFlags.JSON,
	}

	return weblib.Crawl(context.Background(), os.Stdout, os.Stderr, settings, fl, params)
}

var CrawlCmd = &cobra.Command{

	Use: "crawl <url>",

	Short: "crawl a web site and persist the results",

	Long: crawlLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = CrawlRun(args)
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
	},
}

func init() {
	extra := func(cmd *cobra.Command) bool {

		return false
	}

	ohelp := CrawlCmd.HelpFunc()
	ousage := CrawlCmd.UsageFunc()

	help := func(cmd *cobra.Command, args []string) {

		if extra(cmd) {
			return
		}
		ohelp(cmd, args)
	}
	usage := func(cmd *cobra.Command) error {
		if extra(cmd) {
			return nil
		}
		return ousage(cmd)
	}

	thelp := func(cmd *cobra.Command, args []string) {
		help(cmd, args)
	}
	tusage := func(cmd *cobra.Command) error {
		return usage(cmd)
	}
	CrawlCmd.SetHelpFunc(thelp)
	CrawlCmd.SetUsageFunc(tusage)

}

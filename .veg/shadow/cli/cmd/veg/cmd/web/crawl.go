package cmdweb

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	libwebcmd "github.com/verdverm/veg/pkg/web/cmd"

	"github.com/verdverm/veg/cmd/veg/flags"
)

var crawlLong = `Crawl a site starting from a seed URL. Discovers links and retrieves content recursively, bounded by depth and page count. Requires a browser provider that supports Crawl (Cloudflare).`

func init() {

	flags.SetupWeb__CrawlFlags(CrawlCmd.Flags(), &(flags.Web__CrawlFlags))

}

func CrawlRun(args []string) (err error) {

	err = libwebcmd.Crawl(args, flags.RootPflags, flags.WebPflags, flags.Web__CrawlFlags)

	return err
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

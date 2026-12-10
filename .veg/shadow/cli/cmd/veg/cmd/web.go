package cmd

import (
	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/cmd/web"

	"github.com/verdverm/veg/cmd/veg/flags"
)

var webLong = `Search, fetch, and crawl web content through configured providers.`

func init() {

	flags.SetupWebPflags(WebCmd.PersistentFlags(), &(flags.WebPflags))

}

var WebCmd = &cobra.Command{

	Use: "web",

	Short: "search, fetch, and crawl web content",

	Long: webLong,
}

func init() {
	extra := func(cmd *cobra.Command) bool {

		return false
	}

	ohelp := WebCmd.HelpFunc()
	ousage := WebCmd.UsageFunc()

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
	WebCmd.SetHelpFunc(thelp)
	WebCmd.SetUsageFunc(tusage)

	WebCmd.AddCommand(cmdweb.SearchCmd)
	WebCmd.AddCommand(cmdweb.FetchCmd)
	WebCmd.AddCommand(cmdweb.CrawlCmd)

}

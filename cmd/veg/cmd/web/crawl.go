package cmdweb

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var crawlLong = `crawl a web site and persist the results`

func CrawlRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var CrawlCmd = &cobra.Command{

	Use: "crawl",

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

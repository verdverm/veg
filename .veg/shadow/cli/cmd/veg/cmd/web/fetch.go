package cmdweb

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	libwebcmd "github.com/verdverm/veg/pkg/web/cmd"

	"github.com/verdverm/veg/cmd/veg/flags"
)

var fetchLong = `Fetch clean, readable content from one or more URLs through the configured browser provider.`

func init() {

	flags.SetupWeb__FetchFlags(FetchCmd.Flags(), &(flags.Web__FetchFlags))

}

func FetchRun(args []string) (err error) {

	err = libwebcmd.Fetch(args, flags.RootPflags, flags.WebPflags, flags.Web__FetchFlags)

	return err
}

var FetchCmd = &cobra.Command{

	Use: "fetch <url> [url2 ...]",

	Short: "fetch a web page",

	Long: fetchLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = FetchRun(args)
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

	ohelp := FetchCmd.HelpFunc()
	ousage := FetchCmd.UsageFunc()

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
	FetchCmd.SetHelpFunc(thelp)
	FetchCmd.SetUsageFunc(tusage)

}

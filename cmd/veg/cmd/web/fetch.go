package cmdweb

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/flags"
	weblib "github.com/verdverm/veg/pkg/web/cli"
)

var fetchLong = `Fetch clean, readable content from one or more URLs through the configured browser provider.`

func init() {

	flags.SetupWeb__FetchFlags(FetchCmd.Flags(), &(flags.Web__FetchFlags))

}

func FetchRun(args []string) (err error) {

	if len(args) < 1 {
		return fmt.Errorf("fetch requires at least one URL argument")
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
	params := weblib.FetchParams{
		URLs:     args,
		Format:   flags.Web__FetchFlags.Format,
		MaxChars: flags.Web__FetchFlags.MaxChars,
		Output:   flags.Web__FetchFlags.Output,
		Outdir:   flags.Web__FetchFlags.Outdir,
		JSON:     flags.Web__FetchFlags.JSON,
		MaxAge:   flags.Web__FetchFlags.MaxAge,
	}

	return weblib.Fetch(context.Background(), os.Stdout, os.Stderr, settings, fl, params)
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

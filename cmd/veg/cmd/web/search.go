package cmdweb

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	weblib "github.com/verdverm/veg/pkg/web/cli"

	"github.com/verdverm/veg/cmd/veg/flags"
)

var searchLong = `Search the web across multiple providers in parallel. Results are merged and deterministically deduplicated.`

func init() {

	flags.SetupWeb__SearchFlags(SearchCmd.Flags(), &(flags.Web__SearchFlags))

}

func SearchRun(args []string) (err error) {

	if len(args) != 1 {
		return fmt.Errorf("search requires exactly one query argument")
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
	params := weblib.SearchParams{
		Query:             args[0],
		Limit:             flags.Web__SearchFlags.Limit,
		Type:              flags.Web__SearchFlags.Type,
		Text:              flags.Web__SearchFlags.Text,
		Highlights:        flags.Web__SearchFlags.Highlights,
		MaxChars:          flags.Web__SearchFlags.MaxChars,
		JSON:              flags.Web__SearchFlags.JSON,
		NoAutoprompt:      flags.Web__SearchFlags.NoAutoprompt,
		Domains:           flags.Web__SearchFlags.Domains,
		ExcludeDomains:    flags.Web__SearchFlags.ExcludeDomains,
		DateStart:         flags.Web__SearchFlags.DateStart,
		DateEnd:           flags.Web__SearchFlags.DateEnd,
		AdditionalQueries: flags.Web__SearchFlags.AdditionalQueries,
		Category:          flags.Web__SearchFlags.Category,
		Dedup:             flags.Web__SearchFlags.Dedup,
	}

	return weblib.Search(context.Background(), os.Stdout, os.Stderr, settings, fl, params)
}

var SearchCmd = &cobra.Command{

	Use: "search <query>",

	Short: "search configured web providers",

	Long: searchLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = SearchRun(args)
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

	ohelp := SearchCmd.HelpFunc()
	ousage := SearchCmd.UsageFunc()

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
	SearchCmd.SetHelpFunc(thelp)
	SearchCmd.SetUsageFunc(tusage)

}

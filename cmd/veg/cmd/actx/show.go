package cmdactx

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/flags"
	actxlib "github.com/verdverm/veg/pkg/actx"
)

var showLong = `output the full content of a context item`

func ShowRun(args []string) (err error) {
	return actxlib.Show(os.Stdout, args[0], flags.ActxPflags.Global)
}

var ShowCmd = &cobra.Command{

	Use: "show <name>",

	Short: "output the full content of a context item",

	Long: showLong,
	Args: cobra.ExactArgs(1),

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = ShowRun(args)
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

	ohelp := ShowCmd.HelpFunc()
	ousage := ShowCmd.UsageFunc()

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
	ShowCmd.SetHelpFunc(thelp)
	ShowCmd.SetUsageFunc(tusage)

}

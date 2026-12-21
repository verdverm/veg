package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/flags"

	"github.com/verdverm/veg/pkg/tui"
)

var tuiLong = `a terminal interface to Veg and CUE`

func TuiRun(args []string) (err error) {

	err = tui.Run(args, flags.RootPflags)

	return err
}

var TuiCmd = &cobra.Command{

	Use: "tui [...route]",

	Short: "a terminal interface to Veg and CUE",

	Long: tuiLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = TuiRun(args)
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

	ohelp := TuiCmd.HelpFunc()
	ousage := TuiCmd.UsageFunc()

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
	TuiCmd.SetHelpFunc(thelp)
	TuiCmd.SetUsageFunc(tusage)

}

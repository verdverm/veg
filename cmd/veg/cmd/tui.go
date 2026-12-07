package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/agent"
	"github.com/verdverm/veg/pkg/tui/modules/home"
	"github.com/verdverm/veg/pkg/tui/modules/info"
	"github.com/verdverm/veg/pkg/tui/modules/search"
)

var tuiLong = `a terminal interface to Veg and CUE`

func TuiRun(args []string) (err error) {
	initialPath := "home"
	if len(args) > 0 {
		initialPath = args[0]
	}

	theme := core.NewTheme(true)
	modules := []core.Module{
		home.NewModule(theme),
		agent.NewModule(theme, core.MockSessions{}),
		search.NewModule(theme),
		info.NewModule(theme),
	}
	return core.Run(modules, initialPath)
}

var TuiCmd = &cobra.Command{

	Use: "tui",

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

package cmdagents

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/flags"
	actxlib "github.com/verdverm/veg/pkg/actx"
)

var listLong = `list agent role definitions`

func ListRun(args []string) (err error) {
	return actxlib.ListAgents(os.Stdout, flags.ActxPflags.Global)
}

var ListCmd = &cobra.Command{

	Use: "list",

	Short: "list agent role definitions",

	Long: listLong,
	Args: cobra.NoArgs,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = ListRun(args)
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

	ohelp := ListCmd.HelpFunc()
	ousage := ListCmd.UsageFunc()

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
	ListCmd.SetHelpFunc(thelp)
	ListCmd.SetUsageFunc(tusage)

}

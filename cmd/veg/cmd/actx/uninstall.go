package cmdactx

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/flags"
	actxlib "github.com/verdverm/veg/pkg/actx"
)

var uninstallLong = `remove skill templates from agent discovery paths`

func init() {

	flags.SetupActx__UninstallFlags(UninstallCmd.Flags(), &(flags.Actx__UninstallFlags))

}

func UninstallRun(args []string) (err error) {
	return actxlib.Uninstall(os.Stdout, flags.ActxPflags.Global, flags.Actx__UninstallFlags.Target)
}

var UninstallCmd = &cobra.Command{

	Use: "uninstall <name>...",

	Short: "remove skill templates from agent discovery paths",

	Long: uninstallLong,
	Args: cobra.NoArgs,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = UninstallRun(args)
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

	ohelp := UninstallCmd.HelpFunc()
	ousage := UninstallCmd.UsageFunc()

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
	UninstallCmd.SetHelpFunc(thelp)
	UninstallCmd.SetUsageFunc(tusage)

}

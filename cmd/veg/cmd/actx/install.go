package cmdactx

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/flags"
	actxlib "github.com/verdverm/veg/pkg/actx"
)

var installLong = `write skill templates to agent discovery paths`

func init() {

	flags.SetupActx__InstallFlags(InstallCmd.Flags(), &(flags.Actx__InstallFlags))

}

func InstallRun(args []string) (err error) {
	return actxlib.Install(os.Stdout, flags.ActxPflags.Global, flags.Actx__InstallFlags.Target)
}

var InstallCmd = &cobra.Command{

	Use: "install <name>...",

	Short: "write skill templates to agent discovery paths",

	Long: installLong,
	Args: cobra.NoArgs,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = InstallRun(args)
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

	ohelp := InstallCmd.HelpFunc()
	ousage := InstallCmd.UsageFunc()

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
	InstallCmd.SetHelpFunc(thelp)
	InstallCmd.SetUsageFunc(tusage)

}

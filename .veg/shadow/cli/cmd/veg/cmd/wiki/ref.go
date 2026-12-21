package cmdwiki

import (
	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/cmd/wiki/ref"
)

var refLong = `manage wiki aggregation references`

var RefCmd = &cobra.Command{

	Use: "ref",

	Short: "manage wiki aggregation references",

	Long: refLong,
}

func init() {
	extra := func(cmd *cobra.Command) bool {

		return false
	}

	ohelp := RefCmd.HelpFunc()
	ousage := RefCmd.UsageFunc()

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
	RefCmd.SetHelpFunc(thelp)
	RefCmd.SetUsageFunc(tusage)

	RefCmd.AddCommand(cmdref.AddCmd)
	RefCmd.AddCommand(cmdref.ListCmd)
	RefCmd.AddCommand(cmdref.RmCmd)

}

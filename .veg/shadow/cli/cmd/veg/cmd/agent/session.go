package cmdagent

import (
	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/cmd/agent/session"
)

var sessionLong = `manage agent sessions`

var SessionCmd = &cobra.Command{

	Use: "session",

	Short: "manage agent sessions",

	Long: sessionLong,
}

func init() {
	extra := func(cmd *cobra.Command) bool {

		return false
	}

	ohelp := SessionCmd.HelpFunc()
	ousage := SessionCmd.UsageFunc()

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
	SessionCmd.SetHelpFunc(thelp)
	SessionCmd.SetUsageFunc(tusage)

	SessionCmd.AddCommand(cmdsession.ExportCmd)

}

package cmdactx

import (
	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/cmd/actx/agentsmd"
)

var agentsmdLong = `view AGENTS.md reference documents`

var AgentsmdCmd = &cobra.Command{

	Use: "agentsmd",

	Short: "view AGENTS.md reference documents",

	Long: agentsmdLong,
}

func init() {
	extra := func(cmd *cobra.Command) bool {

		return false
	}

	ohelp := AgentsmdCmd.HelpFunc()
	ousage := AgentsmdCmd.UsageFunc()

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
	AgentsmdCmd.SetHelpFunc(thelp)
	AgentsmdCmd.SetUsageFunc(tusage)

	AgentsmdCmd.AddCommand(cmdagentsmd.ListCmd)
	AgentsmdCmd.AddCommand(cmdagentsmd.ShowCmd)

}

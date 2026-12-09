package cmdactx

import (
	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/cmd/actx/agents"
)

var agentsLong = `view agent role definitions`

var AgentsCmd = &cobra.Command{

	Use: "agents",

	Short: "view agent role definitions",

	Long: agentsLong,
}

func init() {
	extra := func(cmd *cobra.Command) bool {

		return false
	}

	ohelp := AgentsCmd.HelpFunc()
	ousage := AgentsCmd.UsageFunc()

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
	AgentsCmd.SetHelpFunc(thelp)
	AgentsCmd.SetUsageFunc(tusage)

	AgentsCmd.AddCommand(cmdagents.ListCmd)
	AgentsCmd.AddCommand(cmdagents.ShowCmd)

}

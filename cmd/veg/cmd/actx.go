package cmd

import (
	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/cmd/actx"

	"github.com/verdverm/veg/cmd/veg/flags"
)

var actxLong = `Manage AGENTS.md reference documents, agent skill templates, and agent role definitions.`

func init() {

	flags.SetupActxPflags(ActxCmd.PersistentFlags(), &(flags.ActxPflags))

}

var ActxCmd = &cobra.Command{

	Use: "actx",

	Short: "manage agent context",

	Long: actxLong,
}

func init() {
	extra := func(cmd *cobra.Command) bool {

		return false
	}

	ohelp := ActxCmd.HelpFunc()
	ousage := ActxCmd.UsageFunc()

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
	ActxCmd.SetHelpFunc(thelp)
	ActxCmd.SetUsageFunc(tusage)

	ActxCmd.AddCommand(cmdactx.StatusCmd)
	ActxCmd.AddCommand(cmdactx.InstallCmd)
	ActxCmd.AddCommand(cmdactx.UninstallCmd)
	ActxCmd.AddCommand(cmdactx.ListCmd)
	ActxCmd.AddCommand(cmdactx.ShowCmd)
	ActxCmd.AddCommand(cmdactx.AgentsCmd)
	ActxCmd.AddCommand(cmdactx.AgentsmdCmd)
	ActxCmd.AddCommand(cmdactx.SkillsCmd)

}

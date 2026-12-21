package cmd

import (
	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/cmd/wiki"
)

var wikiLong = `Manage local knowledge sources, indexes, search, and mechanical wiki operations.`

var WikiCmd = &cobra.Command{

	Use: "wiki",

	Short: "manage local knowledge sources and indexes",

	Long: wikiLong,
}

func init() {
	extra := func(cmd *cobra.Command) bool {

		return false
	}

	ohelp := WikiCmd.HelpFunc()
	ousage := WikiCmd.UsageFunc()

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
	WikiCmd.SetHelpFunc(thelp)
	WikiCmd.SetUsageFunc(tusage)

	WikiCmd.AddCommand(cmdwiki.InitCmd)
	WikiCmd.AddCommand(cmdwiki.ListCmd)
	WikiCmd.AddCommand(cmdwiki.ShowCmd)
	WikiCmd.AddCommand(cmdwiki.CreateCmd)
	WikiCmd.AddCommand(cmdwiki.RemoveCmd)
	WikiCmd.AddCommand(cmdwiki.RenameCmd)
	WikiCmd.AddCommand(cmdwiki.IncludeCmd)
	WikiCmd.AddCommand(cmdwiki.ExcludeCmd)
	WikiCmd.AddCommand(cmdwiki.RefCmd)
	WikiCmd.AddCommand(cmdwiki.UpdateCmd)
	WikiCmd.AddCommand(cmdwiki.EmbedCmd)
	WikiCmd.AddCommand(cmdwiki.CleanupCmd)
	WikiCmd.AddCommand(cmdwiki.StatusCmd)
	WikiCmd.AddCommand(cmdwiki.GetCmd)
	WikiCmd.AddCommand(cmdwiki.SearchCmd)
	WikiCmd.AddCommand(cmdwiki.ExportCmd)
	WikiCmd.AddCommand(cmdwiki.GraphCmd)
	WikiCmd.AddCommand(cmdwiki.LintCmd)
	WikiCmd.AddCommand(cmdwiki.DoctorCmd)

}

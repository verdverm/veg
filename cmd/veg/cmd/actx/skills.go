package cmdactx

import (
	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/cmd/actx/skills"
)

var skillsLong = `view agent skill templates`

var SkillsCmd = &cobra.Command{

	Use: "skills",

	Short: "view agent skill templates",

	Long: skillsLong,
}

func init() {
	extra := func(cmd *cobra.Command) bool {

		return false
	}

	ohelp := SkillsCmd.HelpFunc()
	ousage := SkillsCmd.UsageFunc()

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
	SkillsCmd.SetHelpFunc(thelp)
	SkillsCmd.SetUsageFunc(tusage)

	SkillsCmd.AddCommand(cmdskills.ListCmd)
	SkillsCmd.AddCommand(cmdskills.ShowCmd)

}

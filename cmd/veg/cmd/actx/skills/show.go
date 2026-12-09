package cmdskills

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/verdverm/veg/pkg/actx/skills"
)

var showLong = `output an agent skill template`

func ShowRun(args []string) (err error) {
	content, err := skills.GetSkillContent(args[0])
	if err != nil {
		return err
	}
	fmt.Println(content)
	return nil
}

var ShowCmd = &cobra.Command{

	Use: "show <name>",

	Short: "output an agent skill template",

	Long: showLong,
	Args: cobra.ExactArgs(1),

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = ShowRun(args)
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

	ohelp := ShowCmd.HelpFunc()
	ousage := ShowCmd.UsageFunc()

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
	ShowCmd.SetHelpFunc(thelp)
	ShowCmd.SetUsageFunc(tusage)

}

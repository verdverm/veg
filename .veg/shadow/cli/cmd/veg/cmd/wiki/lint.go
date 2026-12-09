package cmdwiki

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var lintLong = `run structural and OKF checks`

func LintRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var LintCmd = &cobra.Command{

	Use: "lint <name>",

	Short: "run structural and OKF checks",

	Long: lintLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = LintRun(args)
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

	ohelp := LintCmd.HelpFunc()
	ousage := LintCmd.UsageFunc()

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
	LintCmd.SetHelpFunc(thelp)
	LintCmd.SetUsageFunc(tusage)

}

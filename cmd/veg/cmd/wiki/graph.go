package cmdwiki

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var graphLong = `generate the wiki link graph`

func GraphRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var GraphCmd = &cobra.Command{

	Use: "graph <name> [--format dot|mermaid|json]",

	Short: "generate the wiki link graph",

	Long: graphLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = GraphRun(args)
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

	ohelp := GraphCmd.HelpFunc()
	ousage := GraphCmd.UsageFunc()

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
	GraphCmd.SetHelpFunc(thelp)
	GraphCmd.SetUsageFunc(tusage)

}

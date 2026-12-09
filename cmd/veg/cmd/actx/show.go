package cmdactx

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var showLong = `output the full content of a context item`

func ShowRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var ShowCmd = &cobra.Command{

	Use: "show <name>",

	Short: "output the full content of a context item",

	Long: showLong,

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

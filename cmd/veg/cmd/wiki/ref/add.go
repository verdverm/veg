package cmdref

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var addLong = `add a wiki source reference`

func AddRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var AddCmd = &cobra.Command{

	Use: "add <wiki> <source>",

	Short: "add a wiki source reference",

	Long: addLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = AddRun(args)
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

	ohelp := AddCmd.HelpFunc()
	ousage := AddCmd.UsageFunc()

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
	AddCmd.SetHelpFunc(thelp)
	AddCmd.SetUsageFunc(tusage)

}

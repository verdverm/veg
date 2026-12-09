package cmdref

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var rmLong = `remove a wiki source reference`

func RmRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var RmCmd = &cobra.Command{

	Use: "rm <wiki> <source>",

	Short: "remove a wiki source reference",

	Long: rmLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = RmRun(args)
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

	ohelp := RmCmd.HelpFunc()
	ousage := RmCmd.UsageFunc()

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
	RmCmd.SetHelpFunc(thelp)
	RmCmd.SetUsageFunc(tusage)

}

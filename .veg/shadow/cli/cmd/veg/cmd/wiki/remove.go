package cmdwiki

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var removeLong = `remove source configuration`

func RemoveRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var RemoveCmd = &cobra.Command{

	Use: "remove <name>",

	Short: "remove source configuration",

	Long: removeLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = RemoveRun(args)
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

	ohelp := RemoveCmd.HelpFunc()
	ousage := RemoveCmd.UsageFunc()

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
	RemoveCmd.SetHelpFunc(thelp)
	RemoveCmd.SetUsageFunc(tusage)

}

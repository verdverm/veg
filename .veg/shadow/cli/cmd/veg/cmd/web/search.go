package cmdweb

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var searchLong = `search configured web providers`

func SearchRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var SearchCmd = &cobra.Command{

	Use: "search <query>",

	Short: "search configured web providers",

	Long: searchLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = SearchRun(args)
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

	ohelp := SearchCmd.HelpFunc()
	ousage := SearchCmd.UsageFunc()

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
	SearchCmd.SetHelpFunc(thelp)
	SearchCmd.SetUsageFunc(tusage)

}

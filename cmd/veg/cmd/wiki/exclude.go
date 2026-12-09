package cmdwiki

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var excludeLong = `exclude source patterns`

func ExcludeRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var ExcludeCmd = &cobra.Command{

	Use: "exclude <name> <patterns...>",

	Short: "exclude source patterns",

	Long: excludeLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = ExcludeRun(args)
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

	ohelp := ExcludeCmd.HelpFunc()
	ousage := ExcludeCmd.UsageFunc()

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
	ExcludeCmd.SetHelpFunc(thelp)
	ExcludeCmd.SetUsageFunc(tusage)

}

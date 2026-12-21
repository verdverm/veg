package cmdwiki

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var includeLong = `include source patterns`

func IncludeRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var IncludeCmd = &cobra.Command{

	Use: "include <name> <patterns...>",

	Short: "include source patterns",

	Long: includeLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = IncludeRun(args)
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

	ohelp := IncludeCmd.HelpFunc()
	ousage := IncludeCmd.UsageFunc()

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
	IncludeCmd.SetHelpFunc(thelp)
	IncludeCmd.SetUsageFunc(tusage)

}

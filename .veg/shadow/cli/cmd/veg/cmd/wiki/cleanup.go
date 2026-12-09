package cmdwiki

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var cleanupLong = `remove index data for deleted files`

func CleanupRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var CleanupCmd = &cobra.Command{

	Use: "cleanup",

	Short: "remove index data for deleted files",

	Long: cleanupLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = CleanupRun(args)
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

	ohelp := CleanupCmd.HelpFunc()
	ousage := CleanupCmd.UsageFunc()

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
	CleanupCmd.SetHelpFunc(thelp)
	CleanupCmd.SetUsageFunc(tusage)

}

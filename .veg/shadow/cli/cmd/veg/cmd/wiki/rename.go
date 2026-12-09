package cmdwiki

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var renameLong = `rename a source`

func RenameRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var RenameCmd = &cobra.Command{

	Use: "rename <old> <new>",

	Short: "rename a source",

	Long: renameLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = RenameRun(args)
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

	ohelp := RenameCmd.HelpFunc()
	ousage := RenameCmd.UsageFunc()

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
	RenameCmd.SetHelpFunc(thelp)
	RenameCmd.SetUsageFunc(tusage)

}

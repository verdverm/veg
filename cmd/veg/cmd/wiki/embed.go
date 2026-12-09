package cmdwiki

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var embedLong = `embed and index source content`

func EmbedRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var EmbedCmd = &cobra.Command{

	Use: "embed",

	Short: "embed and index source content",

	Long: embedLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = EmbedRun(args)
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

	ohelp := EmbedCmd.HelpFunc()
	ousage := EmbedCmd.UsageFunc()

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
	EmbedCmd.SetHelpFunc(thelp)
	EmbedCmd.SetUsageFunc(tusage)

}

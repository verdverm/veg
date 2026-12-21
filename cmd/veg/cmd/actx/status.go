package cmdactx

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/verdverm/veg/cmd/veg/flags"
	actxlib "github.com/verdverm/veg/pkg/actx"
)

var statusLong = `show installed skills and available context items`

func StatusRun(args []string) (err error) {
	return actxlib.Status(os.Stdout, flags.ActxPflags.Global)
}

var StatusCmd = &cobra.Command{

	Use: "status",

	Short: "show installed skills and available context items",

	Long: statusLong,
	Args: cobra.NoArgs,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = StatusRun(args)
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

	ohelp := StatusCmd.HelpFunc()
	ousage := StatusCmd.UsageFunc()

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
	StatusCmd.SetHelpFunc(thelp)
	StatusCmd.SetUsageFunc(tusage)

}

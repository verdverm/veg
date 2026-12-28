package cmdchat

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	agentcmd "github.com/verdverm/veg/pkg/agent/cmd"

	"github.com/verdverm/veg/cmd/veg/flags"
)

var exportLong = `Export sessions to .sessions/veg/<sid>/`

func init() {

	flags.SetupAgent__chat__ExportFlags(ExportCmd.Flags(), &(flags.Agent__chat__ExportFlags))

}

func ExportRun(args []string) (err error) {

	err = agentcmd.SessionExport(args, flags.RootPflags, flags.AgentPflags, flags.Agent__ChatPflags, flags.Agent__chat__ExportFlags.Format)

	return err
}

var ExportCmd = &cobra.Command{

	Use: "export <sid>...",

	Short: "export sessions",

	Long: exportLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = ExportRun(args)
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

	ohelp := ExportCmd.HelpFunc()
	ousage := ExportCmd.UsageFunc()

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
	ExportCmd.SetHelpFunc(thelp)
	ExportCmd.SetUsageFunc(tusage)

}

package cmdwiki

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var doctorLong = `diagnose wiki configuration and indexes`

func DoctorRun(args []string) (err error) {

	// you can safely comment this print out
	fmt.Println("not implemented")

	return err
}

var DoctorCmd = &cobra.Command{

	Use: "doctor <name> [--fix]",

	Short: "diagnose wiki configuration and indexes",

	Long: doctorLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = DoctorRun(args)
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

	ohelp := DoctorCmd.HelpFunc()
	ousage := DoctorCmd.UsageFunc()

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
	DoctorCmd.SetHelpFunc(thelp)
	DoctorCmd.SetUsageFunc(tusage)

}

package cmdagentsmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/verdverm/veg/pkg/actx/agentsmd"
)

var showLong = `output an AGENTS.md reference document`

func ShowRun(args []string) (err error) {
	detail := "summary"
	if len(args) > 0 {
		detail = strings.ToLower(args[0])
	}
	content, err := agentsmd.GetContent(detail)
	if err != nil {
		valid, validErr := agentsmd.ValidNames()
		if validErr == nil {
			return fmt.Errorf("invalid detail %q - valid details: %s", detail, strings.Join(valid, ", "))
		}
		return err
	}
	fmt.Println(content)
	return nil
}

var ShowCmd = &cobra.Command{

	Use: "show <detail>",

	Short: "output an AGENTS.md reference document",

	Long: showLong,
	Args: cobra.MaximumNArgs(1),

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = ShowRun(args)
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

	ohelp := ShowCmd.HelpFunc()
	ousage := ShowCmd.UsageFunc()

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
	ShowCmd.SetHelpFunc(thelp)
	ShowCmd.SetUsageFunc(tusage)

}

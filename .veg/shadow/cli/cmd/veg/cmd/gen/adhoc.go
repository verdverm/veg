package cmdgen

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	gencmd "github.com/verdverm/veg/pkg/gen/cmd"

	"github.com/verdverm/veg/cmd/veg/flags"
)

var adhocLong = `Render one-off template and data mappings without project generator enrichment

# Render a template
  veg gen adhoc input.cue -T template.txt
  veg gen adhoc input.yaml schema.cue -T template.txt

# Add partials to the template context
  veg gen adhoc input.cue -T template.txt -P partial.txt

# Template mapping format: <filepath>:<?cuepath>@<schema>=<?outpath>
  -T templateA.txt -T templateB.txt
  -T templateA.txt:foo
  -T templateB.txt:sub.val@schemas.val
  -T templateA.txt=a.txt
  -T templateA.txt:='{{ .name | lower }}.txt'

# Data files (no template path, format inferred from output extension)
  -T :sub.val='{{ .name | lower }}.json'

# Repeated templates use a [] outpath prefix
  -T template.txt:items='[]out/{{ .filepath }}.txt'
  -T :items='[]out/{{ .filepath }}.yaml'

# Output everything to a directory
  -O out -T types.go -T handlers.go

# Turn adhoc flags into a reusable generator module
  veg gen adhoc app.cue -T template.txt --as-module github.com/user/gen`

func init() {

	flags.SetupGen__AdhocFlags(AdhocCmd.Flags(), &(flags.Gen__AdhocFlags))

}

func AdhocRun(args []string) (err error) {

	err = gencmd.Adhoc(args, flags.RootPflags, flags.Gen__AdhocFlags)

	return err
}

var AdhocCmd = &cobra.Command{

	Use: "adhoc [files...]",

	Short: "render one-off template and data mappings",

	Long: adhocLong,

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = AdhocRun(args)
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

	ohelp := AdhocCmd.HelpFunc()
	ousage := AdhocCmd.UsageFunc()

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
	AdhocCmd.SetHelpFunc(thelp)
	AdhocCmd.SetUsageFunc(tusage)

}

package cmd

import (
	"fmt"
	"os"

	"path/filepath"

	"github.com/spf13/cobra"

	gencmd "github.com/verdverm/veg/pkg/gen/cmd"

	"github.com/verdverm/veg/cmd/veg/cmd/gen"

	"github.com/verdverm/veg/cmd/veg/flags"
)

var genLong = `veg unifies CUE with Go's text/template system and diff3
  build reusable and modular generators
  edit and regenerate those files while keeping changes

# Run project generators declared in CUE
  veg gen
  veg gen -G Cli

# Render one-off template mappings with veg gen adhoc
  veg gen adhoc input.cue -T template.txt

# Turn adhoc flags into a reusable generator module
  veg gen adhoc [entrypoints] -T ... --as-module [name]

# Bootstrap a new generator module
  veg gen init github.com/verdverm/demos

# List available generators
  veg gen list`

func init() {

	flags.SetupGenFlags(GenCmd.Flags(), &(flags.GenFlags))

}

func GenRun(args []string) (err error) {

	err = gencmd.Run(args, flags.RootPflags, flags.GenFlags)

	return err
}

var GenCmd = &cobra.Command{

	Use: "gen [files...]",

	Aliases: []string{
		"G",
	},

	Short: "CUE powered code generation",

	Long: genLong,

	ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		glob := toComplete + "*"
		matches, _ := filepath.Glob(glob)
		return matches, cobra.ShellCompDirectiveDefault
	},

	Run: func(cmd *cobra.Command, args []string) {

		var err error

		// Argument Parsing

		err = GenRun(args)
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

	ohelp := GenCmd.HelpFunc()
	ousage := GenCmd.UsageFunc()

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
	GenCmd.SetHelpFunc(thelp)
	GenCmd.SetUsageFunc(tusage)

	GenCmd.AddCommand(cmdgen.AdhocCmd)
	GenCmd.AddCommand(cmdgen.InitCmd)
	GenCmd.AddCommand(cmdgen.InfoCmd)
	GenCmd.AddCommand(cmdgen.ListCmd)

}


package flags

import (
	"github.com/spf13/pflag"
)

var _ *pflag.FlagSet

var Agent__chat__ExportFlagSet *pflag.FlagSet

type Agent__chat__ExportFlagpole struct {
	Format string
}

var Agent__chat__ExportFlags Agent__chat__ExportFlagpole

func SetupAgent__chat__ExportFlags(fset *pflag.FlagSet, fpole *Agent__chat__ExportFlagpole) {
	// flags

	fset.StringVarP(&(fpole.Format), "format", "", "default", "export format: json or a template name (minimal, default, verbose)")
}

func init() {
	Agent__chat__ExportFlagSet = pflag.NewFlagSet("Agent__chat__Export", pflag.ContinueOnError)

	SetupAgent__chat__ExportFlags(Agent__chat__ExportFlagSet, &Agent__chat__ExportFlags)

}

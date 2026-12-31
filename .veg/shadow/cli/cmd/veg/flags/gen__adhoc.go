package flags

import (
	"github.com/spf13/pflag"
)

var _ *pflag.FlagSet

var Gen__AdhocFlagSet *pflag.FlagSet

type Gen__AdhocFlagpole struct {
	Template []string
	Partial  []string
	Outdir   string
	AsModule string
}

var Gen__AdhocFlags Gen__AdhocFlagpole

func SetupGen__AdhocFlags(fset *pflag.FlagSet, fpole *Gen__AdhocFlagpole) {
	// flags

	fset.StringArrayVarP(&(fpole.Template), "template", "T", nil, "template mapping to render, see help for format")
	fset.StringArrayVarP(&(fpole.Partial), "partial", "P", nil, "file globs to partial templates to register with the templates")
	fset.StringVarP(&(fpole.Outdir), "outdir", "O", "", "base directory to write all output")
	fset.StringVarP(&(fpole.AsModule), "as-module", "", "", "<github.com/username/<name>> like value for the generator module made from the given flags")
}

func init() {
	Gen__AdhocFlagSet = pflag.NewFlagSet("Gen__Adhoc", pflag.ContinueOnError)

	SetupGen__AdhocFlags(Gen__AdhocFlagSet, &Gen__AdhocFlags)

}

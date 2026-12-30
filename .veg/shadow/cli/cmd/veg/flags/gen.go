package flags

import (
	"github.com/spf13/pflag"
)

var _ *pflag.FlagSet

var GenFlagSet *pflag.FlagSet

type GenFlagpole struct {
	Generator   []string
	Template    []string
	Partial     []string
	KeepDeleted bool
	Exec        bool
	AsModule    string
	Outdir      string
}

var GenFlags GenFlagpole

func SetupGenFlags(fset *pflag.FlagSet, fpole *GenFlagpole) {
	// flags

	fset.StringArrayVarP(&(fpole.Generator), "generator", "G", nil, "generator tags to run, default is all, or none if -T is used")
	fset.StringArrayVarP(&(fpole.Template), "template", "T", nil, "template mapping to render, see help for format")
	fset.StringArrayVarP(&(fpole.Partial), "partial", "P", nil, "file globs to partial templates to register with the templates")
	fset.BoolVarP(&(fpole.KeepDeleted), "keep-deleted", "", false, "keep files that would be deleted after code generation")
	fset.BoolVarP(&(fpole.Exec), "exec", "", false, "enable pre/post-exec support when generating code")
	fset.StringVarP(&(fpole.AsModule), "as-module", "", "", "<github.com/username/<name>> like value for the generator module made from the given flags")
	fset.StringVarP(&(fpole.Outdir), "outdir", "O", "", "base directory to write all output u")
}

func init() {
	GenFlagSet = pflag.NewFlagSet("Gen", pflag.ContinueOnError)

	SetupGenFlags(GenFlagSet, &GenFlags)

}

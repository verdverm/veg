package flags

import (
	"github.com/spf13/pflag"
)

var _ *pflag.FlagSet

var GenFlagSet *pflag.FlagSet

type GenFlagpole struct {
	Generator   []string
	KeepDeleted bool
	Exec        bool
	Outdir      string
}

var GenFlags GenFlagpole

func SetupGenFlags(fset *pflag.FlagSet, fpole *GenFlagpole) {
	// flags

	fset.StringArrayVarP(&(fpole.Generator), "generator", "G", nil, "generator tags to run, default is all")
	fset.BoolVarP(&(fpole.KeepDeleted), "keep-deleted", "", false, "keep files that would be deleted after code generation")
	fset.BoolVarP(&(fpole.Exec), "exec", "", false, "enable pre/post-exec support when generating code")
	fset.StringVarP(&(fpole.Outdir), "outdir", "O", "", "base directory to write all output u")
}

func init() {
	GenFlagSet = pflag.NewFlagSet("Gen", pflag.ContinueOnError)

	SetupGenFlags(GenFlagSet, &GenFlags)

}

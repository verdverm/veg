package flags

import (
	"github.com/spf13/pflag"
)

var _ *pflag.FlagSet

var ActxFlagSet *pflag.FlagSet

type ActxPflagpole struct {
	Global bool
}

func SetupActxPflags(fset *pflag.FlagSet, fpole *ActxPflagpole) {
	// pflags

	fset.BoolVarP(&(fpole.Global), "global", "", false, "target global (home directory) scope instead of project-local")
}

var ActxPflags ActxPflagpole

func init() {
	ActxFlagSet = pflag.NewFlagSet("Actx", pflag.ContinueOnError)

	SetupActxPflags(ActxFlagSet, &ActxPflags)

}

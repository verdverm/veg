package flags

import (
	"github.com/spf13/pflag"
)

var _ *pflag.FlagSet

var Actx__InstallFlagSet *pflag.FlagSet

type Actx__InstallFlagpole struct {
	Target string
}

var Actx__InstallFlags Actx__InstallFlagpole

func SetupActx__InstallFlags(fset *pflag.FlagSet, fpole *Actx__InstallFlagpole) {
	// flags

	fset.StringVarP(&(fpole.Target), "target", "", "all", "agent target [claude,codex,opencode,all]")
}

func init() {
	Actx__InstallFlagSet = pflag.NewFlagSet("Actx__Install", pflag.ContinueOnError)

	SetupActx__InstallFlags(Actx__InstallFlagSet, &Actx__InstallFlags)

}

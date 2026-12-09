package flags

import (
	"github.com/spf13/pflag"
)

var _ *pflag.FlagSet

var Actx__UninstallFlagSet *pflag.FlagSet

type Actx__UninstallFlagpole struct {
	Target string
}

var Actx__UninstallFlags Actx__UninstallFlagpole

func SetupActx__UninstallFlags(fset *pflag.FlagSet, fpole *Actx__UninstallFlagpole) {
	// flags

	fset.StringVarP(&(fpole.Target), "target", "", "all", "agent target [claude,codex,opencode,all]")
}

func init() {
	Actx__UninstallFlagSet = pflag.NewFlagSet("Actx__Uninstall", pflag.ContinueOnError)

	SetupActx__UninstallFlags(Actx__UninstallFlagSet, &Actx__UninstallFlags)

}

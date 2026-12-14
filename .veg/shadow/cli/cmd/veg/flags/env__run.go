package flags

import (
	"github.com/spf13/pflag"
)

var _ *pflag.FlagSet

var Env__RunFlagSet *pflag.FlagSet

type Env__RunFlagpole struct {
	Command string
	Image   string
	Steps   string
}

var Env__RunFlags Env__RunFlagpole

func SetupEnv__RunFlags(fset *pflag.FlagSet, fpole *Env__RunFlagpole) {
	// flags

	fset.StringVarP(&(fpole.Command), "cmd", "c", "", "the command to run, if none by default or to override")
	fset.StringVarP(&(fpole.Image), "img", "", "", "run an image directly (registry ref, veg:// ref, or uuid:version), bypassing target selection")
	fset.StringVarP(&(fpole.Steps), "steps", "", "", "CUE path to a reusable list of steps to apply to the image")
}

func init() {
	Env__RunFlagSet = pflag.NewFlagSet("Env__Run", pflag.ContinueOnError)

	SetupEnv__RunFlags(Env__RunFlagSet, &Env__RunFlags)

}

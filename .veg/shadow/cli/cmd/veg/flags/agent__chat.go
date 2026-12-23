package flags

import (
	"github.com/spf13/pflag"
)

var _ *pflag.FlagSet

var Agent__ChatFlagSet *pflag.FlagSet

type Agent__ChatPflagpole struct {
	Sid               string
	Agent             string
	Model             string
	Env               string
	Src               string
	ParallelToolCalls bool
}

func SetupAgent__ChatPflags(fset *pflag.FlagSet, fpole *Agent__ChatPflagpole) {
	// pflags

	fset.StringVarP(&(fpole.Sid), "sid", "", "", "session id to continue from")
	fset.StringVarP(&(fpole.Agent), "agent", "", "", "override the default agent")
	fset.StringVarP(&(fpole.Model), "model", "", "", "override the default model")
	fset.StringVarP(&(fpole.Env), "env", "", "", "override the default environ")
	fset.StringVarP(&(fpole.Src), "src", "", "", "override the default source, a dir or a repo ref: github.com/org/repo[@branch|tag|hash|ref]")
	fset.BoolVarP(&(fpole.ParallelToolCalls), "parallel-tool-calls", "", false, "run tool calls in a response concurrently instead of sequentially (can race on dependent calls)")
}

var Agent__ChatPflags Agent__ChatPflagpole

func init() {
	Agent__ChatFlagSet = pflag.NewFlagSet("Agent__Chat", pflag.ContinueOnError)

	SetupAgent__ChatPflags(Agent__ChatFlagSet, &Agent__ChatPflags)

}

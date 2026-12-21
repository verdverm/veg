package flags

import (
	"github.com/spf13/pflag"
)

var _ *pflag.FlagSet

var Web__FetchFlagSet *pflag.FlagSet

type Web__FetchFlagpole struct {
	Format   string
	MaxChars int
	Output   string
	Outdir   string
	JSON     bool
	MaxAge   int
}

var Web__FetchFlags Web__FetchFlagpole

func SetupWeb__FetchFlags(fset *pflag.FlagSet, fpole *Web__FetchFlagpole) {
	// flags

	fset.StringVarP(&(fpole.Format), "format", "", "markdown", "output format: text or markdown")
	fset.IntVarP(&(fpole.MaxChars), "max-chars", "", 5000, "max characters per page")
	fset.StringVarP(&(fpole.Output), "output", "", "stdout", "write to stdout or file(s)")
	fset.StringVarP(&(fpole.Outdir), "outdir", "o", ".", "output directory for --output file")
	fset.BoolVarP(&(fpole.JSON), "json", "", false, "output raw JSON")
	fset.IntVarP(&(fpole.MaxAge), "max-age", "", 0, "max age in hours for cached content")
}

func init() {
	Web__FetchFlagSet = pflag.NewFlagSet("Web__Fetch", pflag.ContinueOnError)

	SetupWeb__FetchFlags(Web__FetchFlagSet, &Web__FetchFlags)

}

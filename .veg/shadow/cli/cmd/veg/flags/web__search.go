package flags

import (
	"github.com/spf13/pflag"
)

var _ *pflag.FlagSet

var Web__SearchFlagSet *pflag.FlagSet

type Web__SearchFlagpole struct {
	Limit             int
	Type              string
	Text              bool
	Highlights        bool
	MaxChars          int
	JSON              bool
	NoAutoprompt      bool
	Domains           []string
	ExcludeDomains    []string
	DateStart         string
	DateEnd           string
	AdditionalQueries []string
	Category          string
	Dedup             string
}

var Web__SearchFlags Web__SearchFlagpole

func SetupWeb__SearchFlags(fset *pflag.FlagSet, fpole *Web__SearchFlagpole) {
	// flags

	fset.IntVarP(&(fpole.Limit), "limit", "n", 10, "max results per provider")
	fset.StringVarP(&(fpole.Type), "type", "", "auto", "search type: auto, fast, instant, deep-lite, deep, deep-reasoning")
	fset.BoolVarP(&(fpole.Text), "text", "", false, "return full text content")
	fset.BoolVarP(&(fpole.Highlights), "highlights", "", false, "return highlights only")
	fset.IntVarP(&(fpole.MaxChars), "max-chars", "", 50000, "max characters when --text")
	fset.BoolVarP(&(fpole.JSON), "json", "", false, "output raw JSON")
	fset.BoolVarP(&(fpole.NoAutoprompt), "no-autoprompt", "", false, "disable EXA autoprompt")
	fset.StringArrayVarP(&(fpole.Domains), "domain", "", []string{}, "require results from domain (repeatable)")
	fset.StringArrayVarP(&(fpole.ExcludeDomains), "exclude-domain", "", []string{}, "exclude domain (repeatable)")
	fset.StringVarP(&(fpole.DateStart), "date-start", "", "", "filter by publish date start (ISO 8601)")
	fset.StringVarP(&(fpole.DateEnd), "date-end", "", "", "filter by publish date end (ISO 8601)")
	fset.StringArrayVarP(&(fpole.AdditionalQueries), "additional-queries", "", []string{}, "additional queries to expand search (repeatable)")
	fset.StringVarP(&(fpole.Category), "category", "", "", "filter by category")
	fset.StringVarP(&(fpole.Dedup), "dedup", "", "", "dedup method: heuristic, none (default from web.search.dedup config)")
}

func init() {
	Web__SearchFlagSet = pflag.NewFlagSet("Web__Search", pflag.ContinueOnError)

	SetupWeb__SearchFlags(Web__SearchFlagSet, &Web__SearchFlags)

}

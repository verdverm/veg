package flags

import (
	"github.com/spf13/pflag"
)

var _ *pflag.FlagSet

var Web__CrawlFlagSet *pflag.FlagSet

type Web__CrawlFlagpole struct {
	Depth      int
	MaxPages   int
	SameDomain bool
	Include    string
	Exclude    string
	JSON       bool
}

var Web__CrawlFlags Web__CrawlFlagpole

func SetupWeb__CrawlFlags(fset *pflag.FlagSet, fpole *Web__CrawlFlagpole) {
	// flags

	fset.IntVarP(&(fpole.Depth), "depth", "", 2, "maximum crawl depth")
	fset.IntVarP(&(fpole.MaxPages), "max-pages", "", 20, "maximum pages to fetch")
	fset.BoolVarP(&(fpole.SameDomain), "same-domain", "", true, "stay within the starting domain")
	fset.StringVarP(&(fpole.Include), "include", "", "", "URL pattern to include")
	fset.StringVarP(&(fpole.Exclude), "exclude", "", "", "URL pattern to exclude")
	fset.BoolVarP(&(fpole.JSON), "json", "", false, "output raw JSON")
}

func init() {
	Web__CrawlFlagSet = pflag.NewFlagSet("Web__Crawl", pflag.ContinueOnError)

	SetupWeb__CrawlFlags(Web__CrawlFlagSet, &Web__CrawlFlags)

}

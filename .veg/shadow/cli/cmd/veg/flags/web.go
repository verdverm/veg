package flags

import (
	"github.com/spf13/pflag"
)

var _ *pflag.FlagSet

var WebFlagSet *pflag.FlagSet

type WebPflagpole struct {
	ProviderGroup   string
	SearchProvider  string
	BrowserProvider string
	NoPersist       bool
	PersistDir      string
	Caller          string
}

func SetupWebPflags(fset *pflag.FlagSet, fpole *WebPflagpole) {
	// pflags

	fset.StringVarP(&(fpole.ProviderGroup), "provider-group", "", "", "provider group preset (overrides configured group)")
	fset.StringVarP(&(fpole.SearchProvider), "search-provider", "", "", "search provider override, comma-separated (exa, tavily, searxng)")
	fset.StringVarP(&(fpole.BrowserProvider), "browser-provider", "", "", "browser provider override (exa, cloudflare, local)")
	fset.BoolVarP(&(fpole.NoPersist), "no-persist", "", false, "skip persisting results to disk")
	fset.StringVarP(&(fpole.PersistDir), "persist-dir", "", "", "override persistence directory")
	fset.StringVarP(&(fpole.Caller), "caller", "", "human", "caller identifier for attribution")
}

var WebPflags WebPflagpole

func init() {
	WebFlagSet = pflag.NewFlagSet("Web", pflag.ContinueOnError)

	SetupWebPflags(WebFlagSet, &WebPflags)

}

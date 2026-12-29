package enrich

import (
	"fmt"

	"cuelang.org/go/cue"

	"github.com/verdverm/veg/pkg/cuetils"
	"github.com/verdverm/veg/pkg/gen"
)

// GenOptions holds explicit settings for decoding generators from CUE without
// depending on command flagpole types or pkg/runtime.
type GenOptions struct {
	Verbosity      int
	Diff3          bool
	Diff3FlagSet   bool
	NoFormat       bool
	RootModuleName string
	CueModuleRoot  string
	CueExtractDir  string
	WorkingDir     string
	CwdToRoot      string
	DepMapping     map[string]string
}

// DecodeGenerators decodes each non-disabled generator from root and copies
// runtime settings onto it. Collection order is preserved.
func DecodeGenerators(gens []*gen.Generator, root cue.Value, opts GenOptions) ([]*gen.Generator, error) {
	for _, G := range gens {
		if G.Disabled {
			continue
		}

		G.Verbosity = opts.Verbosity
		G.Diff3FlagSet = opts.Diff3FlagSet
		G.UseDiff3 = opts.Diff3
		G.NoFormat = opts.NoFormat

		G.RootModuleName = opts.RootModuleName
		G.CueModuleRoot = opts.CueModuleRoot
		G.CueExtractDir = opts.CueExtractDir
		G.WorkingDir = opts.WorkingDir
		G.CwdToRoot = opts.CwdToRoot
		G.DepMapping = opts.DepMapping

		if opts.Verbosity > 1 {
			fmt.Println("Loading Generator:", G.Veg.Metadata.Name)
		}

		errs := G.DecodeFromCUE(root)
		if len(errs) != 0 {
			var emsg string
			for _, err := range errs {
				err = cuetils.ExpandCueError(err)
				emsg += fmt.Sprintf("%s\n", err.Error())
			}
			return nil, fmt.Errorf("while decoding %s:\n%s", G.Veg.Path, emsg)
		}

		const warnModuleAuthorFmtStr = `
		You are running the %q generator at %q
			with ModuleName: ""

		Note, that when running veg from inside a generator module,
		it currently must be run from the root.

		See GitHub issue: https://github.com/verdverm/veg/issues/103
		`
		if G.ModuleName == "" || G.ModuleName == opts.RootModuleName {
			if opts.Verbosity > 0 {
				fmt.Printf(warnModuleAuthorFmtStr, G.Veg.Metadata.Name, G.Veg.Path)
			}
		}
	}
	return gens, nil
}

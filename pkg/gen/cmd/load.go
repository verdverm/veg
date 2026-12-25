package cmd

import (
	"fmt"

	"github.com/verdverm/veg/pkg/enrich"
	"github.com/verdverm/veg/pkg/gen"
)

// EnrichLoad runs datamodel and generator enrichment over the already-loaded
// CUE value, or reloads CUE first when fast is false. Used by gen and create for
// in-memory re-decode after filling create inputs; no watch or mutex coupling.
func (R *Runtime) EnrichLoad(fast bool) (err error) {
	if R.Flags.Verbosity > 1 {
		fmt.Printf("Runtime.EnrichLoad(%v)\n", fast)
	}

	if !fast {
		if err = R.Load(); err != nil {
			return err
		}
	}

	return R.localEnrich()
}

func (R *Runtime) localEnrich() error {
	// Decode datamodels unfiltered so history FillPath into R.Value is complete
	// before generator decode, then select and decode only requested generators.
	if err := R.EnrichWith(enrich.Options{
		SkipAgenticConfig:    true,
		DecodeDatamodels:     true,
		EnrichDatamodelValue: true,
	}); err != nil {
		return err
	}

	gens := R.GenFlags.Generator
	if len(R.GenFlags.Template) > 0 && len(gens) == 0 {
		// Adhoc mode omits project generators unless -G is set.
		gens = []string{"VEG_ADHOC_OMIT_GENERATORS"}
	}
	selected := enrich.FilterNames(R.Generators, func(g *gen.Generator) string {
		return g.Veg.Metadata.Name
	}, gens)
	decoded, err := enrich.DecodeGenerators(selected, R.Value, R.genOptionsValue())
	if err != nil {
		return err
	}
	R.Generators = decoded

	return R.Initialize()
}

func (R *Runtime) genOptionsValue() enrich.GenOptions {
	rootModule := ""
	if len(R.BuildInstances) > 0 {
		rootModule = R.BuildInstances[0].Module
	}
	return enrich.GenOptions{
		Verbosity:      R.Flags.Verbosity,
		Diff3:          R.GenFlags.Diff3,
		Diff3FlagSet:   R.Diff3FlagSet,
		NoFormat:       R.GenFlags.NoFormat,
		RootModuleName: rootModule,
		CueModuleRoot:  R.CueModuleRoot,
		CueExtractDir:  R.CueExtractDir,
		WorkingDir:     R.WorkingDir,
		CwdToRoot:      R.CwdToRoot,
		DepMapping:     R.DepMapping,
	}
}

func (R *Runtime) Initialize() error {
	if R.Flags.Verbosity > 1 {
		fmt.Printf("Runtime.Initialize()\n")
	}

	return R.CreateAdhocGenerator()
}

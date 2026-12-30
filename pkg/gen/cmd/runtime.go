package cmd

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/cuetils"
	"github.com/verdverm/veg/pkg/gen"
	"github.com/verdverm/veg/pkg/runtime"
)

// gen.Runtime extends the common runtime.Runtime
type Runtime struct {
	*runtime.Runtime

	// Setup options
	GenFlags flags.GenFlagpole
}

func NewGenRuntime(RT *runtime.Runtime, gflags flags.GenFlagpole) *Runtime {
	return &Runtime{
		Runtime:  RT,
		GenFlags: gflags,
	}
}

func prepRuntime(args []string, rflags flags.RootPflagpole, gflags flags.GenFlagpole) (*Runtime, error) {
	r, err := runtime.New(args, rflags)
	if err != nil {
		return nil, err
	}
	R := NewGenRuntime(r, gflags)

	if R.Flags.Verbosity > 1 {
		fmt.Println("CueDirs:", R.CueModuleRoot, R.CueExtractDir, R.WorkingDir, R.CwdToRoot)
	}

	if err = R.Load(); err != nil {
		cuetils.PrintCueError(err)
		return R, fmt.Errorf("while loading generators: %w", err)
	}
	if err = R.Enrich(); err != nil {
		cuetils.PrintCueError(err)
		return R, fmt.Errorf("while loading generators: %w", err)
	}

	R.SelectGenerators()
	if err = R.CreateAdhocGenerator(); err != nil {
		return R, err
	}
	if len(R.Generators) == 0 {
		return R, fmt.Errorf("no generators found")
	}

	return R, nil
}

func (R *Runtime) WriteOutput() []error {
	var errs []error
	if R.Flags.Verbosity > 0 {
		fmt.Println("Writing output")
	}

	for _, G := range R.Generators {
		gerrs := G.Write(R.OutputDir(R.GenFlags.Outdir), R.ShadowDir())
		errs = append(errs, gerrs...)
	}

	return errs
}

const SHADOW_DIR = ".veg/shadow/"

// ShadowDir returns the absolute path to shadow dir for this runtime.
// It accounts for module root and relative directories.
func (R *Runtime) ShadowDir() string {
	return filepath.Join(R.CueModuleRoot, SHADOW_DIR, R.RootToCwd, R.GenFlags.Outdir)
}

func (R *Runtime) RunGenerators() []error {
	start := time.Now()
	defer func() {
		end := time.Now()
		R.Stats.Add("gen/run", end.Sub(start))
	}()

	var errs []error

	for _, G := range R.Generators {
		gerrs := R.RunGenerator(G)
		if len(gerrs) > 0 {
			errs = append(errs, gerrs...)
		}
	}

	return errs
}

func (R *Runtime) RunGenerator(G *gen.Generator) (errs []error) {
	if G.Disabled {
		return
	}

	outputDir := filepath.Join(R.OutputDir(R.GenFlags.Outdir), G.OutputPath())
	shadowDir := filepath.Join(R.ShadowDir(), G.ShadowPath())

	if G.UseDiff3 {
		err := G.LoadShadow(shadowDir)
		if err != nil {
			return []error{err}
		}
	}

	errsG := G.GenerateFiles(outputDir)
	if len(errsG) > 0 {
		errs = append(errs, errsG...)
		return errs
	}

	for _, sg := range G.Generators {
		sg.UseDiff3 = G.UseDiff3
		sgerrs := R.RunGenerator(sg)
		if len(sgerrs) > 0 {
			errs = append(errs, sgerrs...)
		}
	}

	return errs
}

func (R *Runtime) PrintStats() {
	gens := []string{}
	for _, G := range R.Generators {
		if !G.Disabled {
			gens = append(gens, G.Name)
		}
	}

	fmt.Printf("\nHof: %s\n==========================\n", "Runtime")
	fmt.Println("\nGens:", gens)
	fmt.Println(R.Stats)

	for _, G := range R.Generators {
		if G.Disabled {
			continue
		}

		G.Stats.CalcTotals(G)
		fmt.Printf("\nGen: %s\n==========================\n", G.Name)
		fmt.Println(G.Stats)
	}
}

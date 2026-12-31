package runtime

import (
	"time"

	"github.com/verdverm/veg/pkg/enrich"
	"github.com/verdverm/veg/pkg/gen"
)

type GeneratorEnricher func(*Runtime, *gen.Generator) error

func (R *Runtime) EnrichGenerators(generators []string, fn GeneratorEnricher) error {
	start := time.Now()
	defer func() {
		R.Stats.Add("enrich/gen", time.Since(start))
	}()

	gs := enrich.Generators(R.Nodes)
	for _, g := range gs {
		g.Verbosity = R.Flags.Verbosity
	}
	R.Generators = FilterNames(gs, generators)

	for _, G := range R.Generators {
		if err := fn(R, G); err != nil {
			return err
		}
	}
	return nil
}

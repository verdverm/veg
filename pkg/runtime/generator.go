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

	var rootModule string
	if len(R.BuildInstances) > 0 {
		rootModule = R.BuildInstances[0].Module
	}
	gs := enrich.Generators(R.Nodes, rootModule)
	R.Generators = enrich.FilterNames(gs, func(g *gen.Generator) string { return g.Veg.Metadata.Name }, generators)

	for _, G := range R.Generators {
		if err := fn(R, G); err != nil {
			return err
		}
	}
	return nil
}

package runtime

import (
	"time"

	"github.com/verdverm/veg/pkg/enrich"
	"github.com/verdverm/veg/pkg/flow/flow"
)

type FlowEnricher func(*Runtime, *flow.Flow) error

func (R *Runtime) EnrichFlows(flows []string, fn FlowEnricher) error {
	start := time.Now()
	defer func() {
		R.Stats.Add("enrich/flow", time.Since(start))
	}()

	fs := enrich.Flows(R.Nodes)
	R.Workflows = FilterNames(fs, flows)

	for _, f := range R.Workflows {
		if err := fn(R, f); err != nil {
			return err
		}
	}
	return nil
}

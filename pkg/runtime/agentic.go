package runtime

import (
	"time"

	"github.com/verdverm/veg/pkg/agent"
	"github.com/verdverm/veg/pkg/enrich"
)

type AgenticEnricher func(*Runtime, *agent.Agentic) error

func (R *Runtime) EnrichAgentic(agents []string, fn AgenticEnricher) error {
	start := time.Now()
	defer func() {
		R.Stats.Add("enrich/agent", time.Since(start))
	}()

	R.Agentics = enrich.Agentics(R.Nodes)
	for _, c := range R.Agentics {
		if err := fn(R, c); err != nil {
			return err
		}
	}
	return nil
}

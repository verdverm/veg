package runtime

import (
	"time"

	"github.com/verdverm/veg/pkg/enrich"
	"github.com/verdverm/veg/pkg/env"
)

type EnvEnricher func(*Runtime, *env.Env) error

func (R *Runtime) EnrichEnv(envs []string, fn EnvEnricher) error {
	start := time.Now()
	defer func() {
		R.Stats.Add("enrich/env", time.Since(start))
	}()

	R.Envs = enrich.Envs(R.Nodes)
	for _, c := range R.Envs {
		if err := fn(R, c); err != nil {
			return err
		}
	}
	return nil
}

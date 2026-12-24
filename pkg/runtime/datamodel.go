package runtime

import (
	"fmt"
	"regexp"
	"time"

	"github.com/verdverm/veg/pkg/datamodel"
	"github.com/verdverm/veg/pkg/enrich"
)

type DatamodelEnricher func(*Runtime, *datamodel.Datamodel) error

func (R *Runtime) EnrichDatamodels(datamodels []string, fn DatamodelEnricher) error {
	start := time.Now()
	defer func() {
		R.Stats.Add("enrich/data", time.Since(start))
	}()

	dms := enrich.Datamodels(R.Nodes)
	if len(datamodels) > 0 {
		filtered := make([]*datamodel.Datamodel, 0, len(dms))
		for _, dm := range dms {
			if matchRegexpName(dm.Veg.Metadata.Name, datamodels) {
				filtered = append(filtered, dm)
			}
		}
		dms = filtered
	}
	R.Datamodels = dms

	for _, dm := range R.Datamodels {
		if err := fn(R, dm); err != nil {
			return err
		}
	}
	return nil
}

func matchRegexpName(name string, patterns []string) bool {
	for _, d := range patterns {
		match, err := regexp.MatchString(d, name)
		if err != nil {
			fmt.Println("error:", err)
			continue
		}
		if match {
			return true
		}
	}
	return false
}

package enrich

import (
	"cuelang.org/go/cue"

	"github.com/verdverm/veg/pkg/datamodel"
)

// DecodeDatamodels runs LoadHistory, CalcDiffs, and EnrichValue on each
// datamodel, filling enriched values back into root at dm.Veg.Path and
// returning the updated root.
func DecodeDatamodels(dms []*datamodel.Datamodel, root cue.Value) (cue.Value, error) {
	for _, dm := range dms {
		if err := dm.LoadHistory(); err != nil {
			return root, err
		}
		if err := dm.CalcDiffs(); err != nil {
			return root, err
		}
		if err := dm.EnrichValue(); err != nil {
			return root, err
		}
		if root.Exists() {
			val := dm.Value.LookupPath(cue.ParsePath(dm.Veg.Label))
			root = root.FillPath(cue.ParsePath(dm.Veg.Path), val)
		}
	}
	return root, nil
}

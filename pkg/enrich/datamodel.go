package enrich

import (
	"cuelang.org/go/cue"

	"github.com/verdverm/veg/pkg/datamodel"
)

// DecodeDatamodels runs LoadHistory and CalcDiffs on each datamodel. When
// enrichValue is set it also injects history into values via EnrichValue and
// fills the enriched value back into root at dm.Veg.Path, returning updated root.
func DecodeDatamodels(dms []*datamodel.Datamodel, root cue.Value, enrichValue bool) (cue.Value, error) {
	for _, dm := range dms {
		if err := dm.LoadHistory(); err != nil {
			return root, err
		}
		if err := dm.CalcDiffs(); err != nil {
			return root, err
		}
		if enrichValue {
			if err := dm.EnrichValue(); err != nil {
				return root, err
			}
			if root.Exists() {
				val := dm.Value.LookupPath(cue.ParsePath(dm.Veg.Label))
				root = root.FillPath(cue.ParsePath(dm.Veg.Path), val)
			}
		}
	}
	return root, nil
}

package cmd

import (
	"fmt"
	"regexp"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/datamodel"
	"github.com/verdverm/veg/pkg/enrich"
	"github.com/verdverm/veg/pkg/runtime"
)

func Run(cmd string, args []string, rflags flags.RootPflagpole, dflags flags.DatamodelPflagpole) error {
	R, err := runtime.New(args, rflags)
	if err != nil {
		return err
	}
	defer R.Close()

	if err = R.Load(); err != nil {
		return err
	}
	if err = R.EnrichWith(enrich.Options{SkipAgenticConfig: true}); err != nil {
		return err
	}
	R.Datamodels = filterDatamodels(R.Datamodels, dflags.Datamodels)
	if _, err = enrich.DecodeDatamodels(R.Datamodels, R.Value, false); err != nil {
		return err
	}

	// fmt.Println("R.dms:", len(R.Datamodels))

	// Now, with our datamodles at hand, run the command
	switch cmd {
	case "list":
		err = list(R, dflags)

	case "tree":
		err = tree(R, dflags)

	case "checkpoint":
		err = checkpoint(R, dflags, flags.Datamodel__CheckpointFlags)

	case "diff":
		err = diff(R, dflags)

	case "log":
		err = log(R, dflags)

	default:
		err = fmt.Errorf("%s command not implemented yet", cmd)
	}

	return err
}

// filterDatamodels preserves the legacy EnrichDatamodels plain-regexp match on
// metadata name, applied before loading history or computing diffs.
func filterDatamodels(dms []*datamodel.Datamodel, patterns []string) []*datamodel.Datamodel {
	if len(patterns) == 0 {
		return dms
	}
	out := make([]*datamodel.Datamodel, 0, len(dms))
	for _, dm := range dms {
		for _, p := range patterns {
			if match, err := regexp.MatchString(p, dm.Veg.Metadata.Name); err == nil && match {
				out = append(out, dm)
				break
			}
		}
	}
	return out
}

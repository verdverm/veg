package enrich

import (
	"fmt"

	"cuelang.org/go/cue"

	"github.com/verdverm/veg/pkg/cuetils"
	"github.com/verdverm/veg/pkg/gen"
)

// DecodeGenerators decodes each non-disabled generator from root and copies
// verbosity onto it. Collection order is preserved.
func DecodeGenerators(gens []*gen.Generator, root cue.Value, verbosity int) ([]*gen.Generator, error) {
	for _, G := range gens {
		if G.Disabled {
			continue
		}

		G.Verbosity = verbosity
		if verbosity > 1 {
			fmt.Println("Loading Generator:", G.Veg.Metadata.Name)
		}

		errs := G.DecodeFromCUE(root)
		if len(errs) != 0 {
			var emsg string
			for _, err := range errs {
				err = cuetils.ExpandCueError(err)
				emsg += fmt.Sprintf("%s\n", err.Error())
			}
			return nil, fmt.Errorf("while decoding %s:\n%s", G.Veg.Path, emsg)
		}
	}
	return gens, nil
}

package cmd

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/mattn/go-zglob"

	"github.com/verdverm/veg/pkg/gen"
)

// SelectGenerators post-filters R.Generators by -G after Enrich has decoded
// all project generators. Adhoc template mode omits project generators unless
// -G was explicitly set.
func (R *Runtime) SelectGenerators() {
	gens := R.GenFlags.Generator
	if len(R.GenFlags.Template) > 0 && len(gens) == 0 {
		R.Generators = nil
		return
	}
	R.Generators = filterNames(R.Generators, func(g *gen.Generator) string {
		return g.Veg.Metadata.Name
	}, gens)
}

func keepPattern(name string, patterns []string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, d := range patterns {
		if strings.HasPrefix(d, "/") && strings.HasSuffix(d, "/") {
			match, err := regexp.MatchString(d, name)
			if err != nil {
				fmt.Println("error:", err)
				return false
			}
			if match {
				return true
			}
		} else if strings.Contains(d, "*") {
			match, err := zglob.Match(d, name)
			if err != nil {
				fmt.Println("error:", err)
				return false
			}
			if match {
				return true
			}
		} else if strings.HasPrefix(name, d) {
			return true
		}
	}
	return false
}

func filterNames[T any](items []T, nameFn func(T) string, patterns []string) []T {
	if len(patterns) == 0 {
		return items
	}
	out := make([]T, 0, len(items))
	for _, item := range items {
		if keepPattern(nameFn(item), patterns) {
			out = append(out, item)
		}
	}
	return out
}

package runtime

// The runtime DAG: pkg/veg is the bottom, the core runtime sits above it, the
// subsystem runtimes sit above that, and the CLI is on top. Layers build on the
// ones below them; nothing points back up.

import (
	"strings"
	"testing"

	"github.com/verdverm/veg/pkg/yagu"
)

const vegPrefix = "github.com/verdverm/veg/"

// pkg/veg is the bottom of the DAG: it may reach stdlib and CUE, no other
// package in this module.
func TestVegPackageIsTheBottomOfTheDAG(t *testing.T) {
	self, err := yagu.ResolveImports("./pkg/veg")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	deps, err := yagu.TransitiveDeps("./pkg/veg")
	if err != nil {
		t.Fatalf("transitive deps: %v", err)
	}
	for _, dep := range deps {
		if strings.HasPrefix(dep, vegPrefix) && !yagu.HasAnyPrefix(dep, self) {
			t.Errorf("pkg/veg depends on %s", dep)
		}
	}
}

// The runtimes sit below the CLI. The subsystem runtimes build on the core
// runtime; none of them may reach up into cmd/veg.
func TestRuntimesDoNotDependOnTheCLI(t *testing.T) {
	yagu.CheckDependencyDirection(t, yagu.DepDirectionRule{
		Name: "runtimes",
		Packages: []string{
			"./pkg/runtime",
			"./pkg/agent/runtime",
			"./pkg/env/cmd",
			"./pkg/flow/cmd",
			"./pkg/gen/cmd",
			"./pkg/datamodel/cmd",
		},
		Allow: []string{"github.com/verdverm/veg/pkg", "github.com/verdverm/veg/cmd/veg/flags"},
		Deny:  []string{"github.com/verdverm/veg/cmd/veg"},
	})
}

func TestAgentRuntimeAndEnrichDAG(t *testing.T) {
    deps, err := yagu.TransitiveDeps("./pkg/agent/runtime/...", "./pkg/enrich")
    if err != nil {
        t.Fatalf("transitive deps: %v", err)
    }
    for _, dep := range deps {
        if dep == "github.com/verdverm/veg/cmd/veg/flags" {
            continue
        }
        if yagu.HasAnyPrefix(dep, []string{
            "github.com/verdverm/veg/pkg/runtime",
            "github.com/verdverm/veg/cmd/veg",
        }) {
            t.Errorf("forbidden dependency %s", dep)
        }
    }
}


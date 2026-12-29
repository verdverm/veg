package runtime

import "github.com/verdverm/veg/pkg/infra"

// EnsureInfra ensures the container client, registry, and Dagger engine.
// Deprecated: prefer pkg/infra helpers or the individual Needs fields.
func EnsureInfra() error {
	return infra.EnsureInfra()
}

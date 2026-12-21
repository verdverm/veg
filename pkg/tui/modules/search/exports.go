package search

import "github.com/verdverm/veg/pkg/tui/modules/search/routes"

// The module's public names re-export the leaves, so callers compose against
// one package.
const (
	// Prefix is the path segment this module owns.
	Prefix = routes.Prefix

	// RouteHistory is the recent-routes path this module serves.
	RouteHistory = routes.History

	// ArgsQuery is the destination argument naming a query term.
	ArgsQuery = routes.ArgsQuery
)

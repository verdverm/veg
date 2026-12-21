// Package search is a second mock module, present to prove the architecture
// claim: a new feature area is a directory plus one line in the registry. It
// owns the `search` prefix and routes to its pages.
//
// The pieces are leaves that never import back up the tree:
//
//	routes/           the paths this module serves and the query argument name
//	pages/history/    the recent-routes list page
//	pages/query/      the results page for one query term
//
// Each page takes the context and arguments it needs directly, so a page is
// usable without the module and the module only wires things together.
package search

import (
	"github.com/verdverm/veg/pkg/runtime"
	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/search/pages/history"
	"github.com/verdverm/veg/pkg/tui/modules/search/pages/query"
	"github.com/verdverm/veg/pkg/tui/modules/search/routes"
)

// Module returns the search registration.
func Module(_ *runtime.Runtime) core.Module {
	m := core.NewModule("search", routes.Prefix)
	m.SetRoute(handle)
	m.AddCommand(core.Command{
		ID:       "search.query.mock",
		Title:    "search mock results",
		Group:    "search",
		Keywords: []string{"search", "lorem"},
		Run:      core.GoTo(routes.Prefix+"/mock", nil),
	})
	m.AddHelp(core.ProseSection("Search",
		"placeholder module: history lists lorem rows, query renders lorem hits",
	))
	return m
}

// handle reads the rest of the path: "history" is the list, any other first
// segment is the query term. The term may also arrive as an argument.
func handle(ctx core.PageCtx, rest []string, args map[string]string) core.Page {
	if len(rest) > 0 && rest[0] == "history" {
		return history.New(ctx)
	}
	q := args[routes.ArgsQuery]
	if len(rest) > 0 {
		q = rest[0]
	}
	return query.New(ctx, q)
}

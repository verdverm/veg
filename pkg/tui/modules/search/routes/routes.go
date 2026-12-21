// Package routes is the search module's path vocabulary: the concrete paths it
// serves and the argument naming a query. It is a leaf so the pages and the
// module can both name a route without importing each other.
package routes

// Prefix is the path segment the search module owns.
const Prefix = "search"

// History is the recent-routes list path.
const History = Prefix + "/history"

// ArgsQuery names the query argument, so a caller can pass a term without
// encoding it in the path: GoTo(Prefix, map[string]string{ArgsQuery: "mock"}).
const ArgsQuery = "q"

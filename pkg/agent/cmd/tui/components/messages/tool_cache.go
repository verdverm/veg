package messages

// cacheComponent renders cache put/write/remove/edit calls. All four share
// one rendering: the key leads, the status trails.
type cacheComponent struct{}

func (cacheComponent) Call(_ Deps, args map[string]any) string {
	return ToolString(args["key"])
}

func (cacheComponent) Response(_ Deps, resp map[string]any) string {
	return responseOrJSON(resp, ToolStatus(resp, "key"))
}

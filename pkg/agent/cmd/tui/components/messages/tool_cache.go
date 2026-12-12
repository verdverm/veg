package messages

// cacheComponent renders cache put/write/remove/edit calls. All four share
// one body layout: the key leads, the status trails. The registry holds one
// instance per registered name so Name reports the call's own name.
type cacheComponent struct {
	name string
}

func (c cacheComponent) Name() string { return c.name }

func (cacheComponent) Call(_ Deps, args map[string]any) string {
	return ToolString(args["key"])
}

func (cacheComponent) Response(_ Deps, resp map[string]any) string {
	return responseOrJSON(resp, ToolStatus(resp, "key"))
}

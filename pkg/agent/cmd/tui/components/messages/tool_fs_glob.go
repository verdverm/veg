package messages

// fsGlobComponent renders path-glob matches.
type fsGlobComponent struct{}

func (fsGlobComponent) Name() string { return "fs_glob" }

func (fsGlobComponent) Call(_ Deps, args map[string]any) string {
	return ToolString(args["glob"])
}

func (fsGlobComponent) Response(_ Deps, resp map[string]any) string {
	extra := ToolStatus(resp, "glob")
	if output := ToolString(resp["output"]); output != "" {
		extra += "\n" + output
	}
	return responseOrJSON(resp, extra)
}

package messages

// fsListComponent renders directory listings.
type fsListComponent struct{}

func (fsListComponent) Name() string { return "fs_list" }

func (fsListComponent) Call(_ Deps, args map[string]any) string {
	return ToolString(args["path"])
}

func (fsListComponent) Response(_ Deps, resp map[string]any) string {
	extra := ToolStatus(resp, "path")
	if output := ToolString(resp["output"]); output != "" {
		extra += "\n" + output
	}
	return responseOrJSON(resp, extra)
}

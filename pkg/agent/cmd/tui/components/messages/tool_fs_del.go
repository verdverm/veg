package messages

// fsDelComponent renders file deletions.
type fsDelComponent struct{}

func (fsDelComponent) Name() string { return "fs_del" }

func (fsDelComponent) Call(_ Deps, args map[string]any) string {
	return ToolString(args["path"])
}

func (fsDelComponent) Response(_ Deps, resp map[string]any) string {
	return responseOrJSON(resp, ToolStatus(resp, "path"))
}

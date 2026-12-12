package messages

// fsMkdirComponent renders directory creation.
type fsMkdirComponent struct{}

func (fsMkdirComponent) Call(_ Deps, args map[string]any) string {
	return ToolString(args["path"])
}

func (fsMkdirComponent) Response(_ Deps, resp map[string]any) string {
	return responseOrJSON(resp, ToolStatus(resp, "path"))
}

package messages

// fsMkdirComponent renders directory creation.
type fsMkdirComponent struct{}

func (fsMkdirComponent) Name() string { return "fs_mkdir" }

func (fsMkdirComponent) Call(_ Deps, args map[string]any) string {
	return ToolString(args["path"])
}

func (fsMkdirComponent) Response(_ Deps, resp map[string]any) string {
	return responseOrJSON(resp, ToolStatus(resp, "path"))
}

package messages

import "strings"

// fsCopyComponent renders file copies.
type fsCopyComponent struct{}

func (fsCopyComponent) Name() string { return "fs_copy" }

func (fsCopyComponent) Call(_ Deps, args map[string]any) string {
	return strings.TrimSpace(ToolString(args["src"]) + " " + ToolString(args["dst"]))
}

func (fsCopyComponent) Response(_ Deps, resp map[string]any) string {
	return responseOrJSON(resp, ToolStatus(resp, "path"))
}

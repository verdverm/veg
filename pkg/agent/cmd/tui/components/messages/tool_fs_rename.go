package messages

import "strings"

// fsRenameComponent renders file renames/moves.
type fsRenameComponent struct{}

func (fsRenameComponent) Name() string { return "fs_rename" }

func (fsRenameComponent) Call(_ Deps, args map[string]any) string {
	return strings.TrimSpace(ToolString(args["src"]) + " " + ToolString(args["dst"]))
}

func (fsRenameComponent) Response(_ Deps, resp map[string]any) string {
	return responseOrJSON(resp, ToolStatus(resp, "path"))
}

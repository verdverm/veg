package messages

import (
	"fmt"
	"strings"
)

// fsGrepComponent renders content searches.
type fsGrepComponent struct{}

func (fsGrepComponent) Name() string { return "fs_grep" }

func (fsGrepComponent) Call(_ Deps, args map[string]any) string {
	return strings.TrimSpace(fmt.Sprintf("%s %s %s", ToolString(args["path"]), ToolString(args["glob"]), ToolString(args["regexp"])))
}

func (fsGrepComponent) Response(_ Deps, resp map[string]any) string {
	extra := ToolStatus(resp, "path")
	if output := ToolString(resp["output"]); output != "" {
		extra += "\n" + output
	}
	return responseOrJSON(resp, extra)
}

package messages

import (
	"fmt"
	"strings"
)

// fsReadComponent renders file reads.
type fsReadComponent struct{}

func (fsReadComponent) Name() string { return "fs_read" }

func (fsReadComponent) Call(d Deps, args map[string]any) string {
	return ToolString(args["path"]) + d.Styles.ToolInfo.Render(ToolReadRange(args))
}

func (fsReadComponent) Response(d Deps, resp map[string]any) string {
	extra := strings.TrimSpace(fmt.Sprintf("%s%s %s", ToolString(resp["path"]), d.Styles.ToolInfo.Render(ToolReadRange(resp)), ToolStatus(resp, "")))
	if resp["truncated"] == true {
		extra += " truncated"
	}
	if content := ToolString(resp["content"]); content != "" {
		extra += "\n" + content
	}
	return responseOrJSON(resp, extra)
}

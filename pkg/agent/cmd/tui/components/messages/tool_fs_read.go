package messages

import (
	"fmt"
	"strings"
)

// fsReadComponent renders file reads.
type fsReadComponent struct{}

func (fsReadComponent) Call(_ Deps, args map[string]any) string {
	return ToolString(args["path"]) + toolInfoStyle.Render(ToolReadRange(args))
}

func (fsReadComponent) Response(_ Deps, resp map[string]any) string {
	extra := strings.TrimSpace(fmt.Sprintf("%s%s %s", ToolString(resp["path"]), toolInfoStyle.Render(ToolReadRange(resp)), ToolStatus(resp, "")))
	if resp["truncated"] == true {
		extra += " truncated"
	}
	if content := ToolString(resp["content"]); content != "" {
		extra += "\n" + content
	}
	return responseOrJSON(resp, extra)
}

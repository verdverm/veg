package messages

import (
	"fmt"
	"strings"
)

type fsReadTool struct{ toolState }

func newFSReadTool(ctx ToolContext) ToolComponent { return &fsReadTool{toolState{ctx: ctx}} }

func (t *fsReadTool) View() string { return renderTool(t.ctx, t) }

func (t *fsReadTool) Call(args map[string]any) string {
	return ToolString(args["path"]) + toolInfoStyle.Render(ToolReadRange(args))
}

func (t *fsReadTool) Response(response map[string]any) string {
	body := strings.TrimSpace(fmt.Sprintf("%s%s %s", ToolString(response["path"]), toolInfoStyle.Render(ToolReadRange(response)), ToolStatus(response, "")))
	if response["truncated"] == true {
		body += " truncated"
	}
	if content := ToolString(response["content"]); content != "" {
		body += "\n" + content
	}
	return responseOrJSON(response, body)
}

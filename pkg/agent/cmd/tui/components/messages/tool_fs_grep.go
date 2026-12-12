package messages

import (
	"fmt"
	"strings"
)

type fsGrepTool struct{ toolState }

func newFSGrepTool(ctx ToolContext) ToolComponent { return &fsGrepTool{toolState{ctx: ctx}} }

func (t *fsGrepTool) View() string { return renderTool(t.ctx, t) }

func (t *fsGrepTool) Call(args map[string]any) string {
	return strings.TrimSpace(fmt.Sprintf("%s %s %s", ToolString(args["path"]), ToolString(args["glob"]), ToolString(args["regexp"])))
}

func (t *fsGrepTool) Response(response map[string]any) string {
	body := ToolStatus(response, "path")
	if output := ToolString(response["output"]); output != "" {
		body += "\n" + output
	}
	return responseOrJSON(response, body)
}

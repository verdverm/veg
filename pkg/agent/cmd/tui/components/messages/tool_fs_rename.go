package messages

import "strings"

type fsRenameTool struct{ toolState }

func newFSRenameTool(ctx ToolContext) ToolComponent { return &fsRenameTool{toolState{ctx: ctx}} }

func (t *fsRenameTool) View() string { return renderTool(t.ctx, t) }

func (t *fsRenameTool) Call(args map[string]any) string {
	return strings.TrimSpace(ToolString(args["src"]) + " " + ToolString(args["dst"]))
}

func (t *fsRenameTool) Response(response map[string]any) string {
	return responseOrJSON(response, ToolStatus(response, "path"))
}

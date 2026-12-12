package messages

import "strings"

type fsCopyTool struct{ toolState }

func newFSCopyTool(ctx ToolContext) ToolComponent { return &fsCopyTool{toolState{ctx: ctx}} }

func (t *fsCopyTool) View() string { return renderTool(t.ctx, t) }

func (t *fsCopyTool) Call(args map[string]any) string {
	return strings.TrimSpace(ToolString(args["src"]) + " " + ToolString(args["dst"]))
}

func (t *fsCopyTool) Response(response map[string]any) string {
	return responseOrJSON(response, ToolStatus(response, "path"))
}

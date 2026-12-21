package messages

import "fmt"

type fsEditTool struct{ toolState }

func newFSEditTool(ctx ToolContext) ToolComponent { return &fsEditTool{toolState{ctx: ctx}} }

func (t *fsEditTool) View() string { return renderTool(t.ctx, t) }

func (t *fsEditTool) Call(args map[string]any) string {
	edits, _ := ToolObjects(args["edits"])
	added, removed := toolEditStats(edits)
	return ToolString(args["path"]) + toolInfoStyle(t.ctx.Deps.Theme).Render(fmt.Sprintf(":+%d/-%d", added, removed))
}

func (t *fsEditTool) Response(response map[string]any) string {
	return responseOrJSON(response, ToolStatus(response, "path"))
}

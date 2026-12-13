package messages

type fsDelTool struct{ toolState }

func newFSDelTool(ctx ToolContext) ToolComponent { return &fsDelTool{toolState{ctx: ctx}} }

func (t *fsDelTool) View() string { return renderTool(t.ctx, t) }

func (t *fsDelTool) Call(args map[string]any) string { return ToolString(args["path"]) }

func (t *fsDelTool) Response(response map[string]any) string {
	return responseOrJSON(response, ToolStatus(response, "path"))
}

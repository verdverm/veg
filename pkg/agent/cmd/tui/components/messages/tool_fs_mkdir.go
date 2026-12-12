package messages

type fsMkdirTool struct{ toolState }

func newFSMkdirTool(ctx ToolContext) ToolComponent { return &fsMkdirTool{toolState{ctx: ctx}} }

func (t *fsMkdirTool) View() string { return renderTool(t.ctx, t) }

func (t *fsMkdirTool) Call(args map[string]any) string { return ToolString(args["path"]) }

func (t *fsMkdirTool) Response(response map[string]any) string {
	return responseOrJSON(response, ToolStatus(response, "path"))
}

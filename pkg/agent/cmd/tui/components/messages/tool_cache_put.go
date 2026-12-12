package messages

type cachePutTool struct{ toolState }

func newCachePutTool(ctx ToolContext) ToolComponent { return &cachePutTool{toolState{ctx: ctx}} }

func (t *cachePutTool) View() string { return renderTool(t.ctx, t) }

func (t *cachePutTool) Call(args map[string]any) string { return ToolString(args["key"]) }

func (t *cachePutTool) Response(response map[string]any) string {
	return responseOrJSON(response, ToolStatus(response, "key"))
}

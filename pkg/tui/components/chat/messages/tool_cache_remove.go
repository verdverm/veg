package messages

type cacheRemoveTool struct{ toolState }

func newCacheRemoveTool(ctx ToolContext) ToolComponent { return &cacheRemoveTool{toolState{ctx: ctx}} }

func (t *cacheRemoveTool) View() string { return renderTool(t.ctx, t) }

func (t *cacheRemoveTool) Call(args map[string]any) string { return ToolString(args["key"]) }

func (t *cacheRemoveTool) Response(response map[string]any) string {
	return responseOrJSON(response, ToolStatus(response, "key"))
}

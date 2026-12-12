package messages

type cacheWriteTool struct{ toolState }

func newCacheWriteTool(ctx ToolContext) ToolComponent { return &cacheWriteTool{toolState{ctx: ctx}} }

func (t *cacheWriteTool) View() string { return renderTool(t.ctx, t) }

func (t *cacheWriteTool) Call(args map[string]any) string { return ToolString(args["key"]) }

func (t *cacheWriteTool) Response(response map[string]any) string {
	return responseOrJSON(response, ToolStatus(response, "key"))
}

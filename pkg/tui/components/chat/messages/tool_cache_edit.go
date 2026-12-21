package messages

type cacheEditTool struct{ toolState }

func newCacheEditTool(ctx ToolContext) ToolComponent { return &cacheEditTool{toolState{ctx: ctx}} }

func (t *cacheEditTool) View() string { return renderTool(t.ctx, t) }

func (t *cacheEditTool) Call(args map[string]any) string { return ToolString(args["key"]) }

func (t *cacheEditTool) Response(response map[string]any) string {
	return responseOrJSON(response, ToolStatus(response, "key"))
}

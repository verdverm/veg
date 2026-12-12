package messages

type fsGlobTool struct{ toolState }

func newFSGlobTool(ctx ToolContext) ToolComponent { return &fsGlobTool{toolState{ctx: ctx}} }

func (t *fsGlobTool) View() string { return renderTool(t.ctx, t) }

func (t *fsGlobTool) Call(args map[string]any) string { return ToolString(args["glob"]) }

func (t *fsGlobTool) Response(response map[string]any) string {
	body := ToolStatus(response, "glob")
	if output := ToolString(response["output"]); output != "" {
		body += "\n" + output
	}
	return responseOrJSON(response, body)
}

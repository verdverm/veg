package messages

type fsListTool struct{ toolState }

func newFSListTool(ctx ToolContext) ToolComponent { return &fsListTool{toolState{ctx: ctx}} }

func (t *fsListTool) View() string { return renderTool(t.ctx, t) }

func (t *fsListTool) Call(args map[string]any) string { return ToolString(args["path"]) }

func (t *fsListTool) Response(response map[string]any) string {
	body := ToolStatus(response, "path")
	if output := ToolString(response["output"]); output != "" {
		body += "\n" + output
	}
	return responseOrJSON(response, body)
}

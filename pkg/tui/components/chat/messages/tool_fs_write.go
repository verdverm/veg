package messages

import "fmt"

type fsWriteTool struct{ toolState }

func newFSWriteTool(ctx ToolContext) ToolComponent { return &fsWriteTool{toolState{ctx: ctx}} }

func (t *fsWriteTool) View() string { return renderTool(t.ctx, t) }

func (t *fsWriteTool) Call(args map[string]any) string {
	content := ToolString(args["content"])
	body := ToolString(args["path"]) + toolInfoStyle(t.ctx.Deps.Theme).Render(fmt.Sprintf(":%d", LineCount(content)))
	if t.ctx.Deps.ToolVerbosity == ToolVerbosityCompact || content == "" {
		return body
	}
	if t.ctx.Deps.ToolVerbosity == ToolVerbosityPreview {
		content = RecentLines(content, 10)
	}
	return body + "\n" + thoughtStyle(t.ctx.Deps.Theme).Render(content)
}

func (t *fsWriteTool) Response(response map[string]any) string {
	return responseOrJSON(response, ToolStatus(response, "path"))
}

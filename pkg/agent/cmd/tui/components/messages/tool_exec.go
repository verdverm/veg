package messages

import "fmt"

type execTool struct{ toolState }

func newExecTool(ctx ToolContext) ToolComponent { return &execTool{toolState{ctx: ctx}} }

func (t *execTool) View() string { return renderTool(t.ctx, t) }

func (t *execTool) Call(args map[string]any) string {
	if script := ToolString(args["script"]); script != "" {
		return fmt.Sprintf("`%s`", script)
	}
	return ""
}

func (t *execTool) Response(response map[string]any) string {
	body := fmt.Sprintf("%s\n--- stdout ---\n%s\n--- stderr ---\n%s\n--- end ---",
		ToolString(response["exitCode"]), ToolString(response["stdout"]), ToolString(response["stderr"]))
	if err := ToolString(response["error"]); err != "" {
		body += "\n" + err
	}
	return responseOrJSON(response, body)
}

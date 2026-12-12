package messages

import "fmt"

// execComponent renders shell command calls.
type execComponent struct{}

func (execComponent) Name() string { return "exec" }

func (execComponent) Call(_ Deps, args map[string]any) string {
	if script := ToolString(args["script"]); script != "" {
		return fmt.Sprintf("`%s`", script)
	}
	return ""
}

func (execComponent) Response(_ Deps, resp map[string]any) string {
	// The status rides in the entry's leading marker slot; repeating it here
	// showed "ok ok 0" on settled calls.
	extra := fmt.Sprintf("%s\n--- stdout ---\n%s\n--- stderr ---\n%s\n--- end ---",
		ToolString(resp["exitCode"]),
		ToolString(resp["stdout"]), ToolString(resp["stderr"]))
	if errText := ToolString(resp["error"]); errText != "" {
		extra += "\n" + errText
	}
	return responseOrJSON(resp, extra)
}

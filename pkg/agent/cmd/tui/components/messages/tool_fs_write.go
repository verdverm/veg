package messages

import "fmt"

// fsWriteComponent renders file writes. Its call body varies with thought
// verbosity: line counts only, a preview, or the full content.
type fsWriteComponent struct{}

func (fsWriteComponent) Name() string { return "fs_write" }

func (fsWriteComponent) Call(d Deps, args map[string]any) string {
	content := ToolString(args["content"])
	result := ToolString(args["path"]) + d.Styles.ToolInfo.Render(fmt.Sprintf(":%d", LineCount(content)))
	if d.ThoughtVerbosity == ThoughtVerbosityLine || content == "" {
		return result
	}
	if d.ThoughtVerbosity == ThoughtVerbosityPreview {
		content = RecentLines(content, 10)
	}
	return result + "\n" + d.Styles.Thought.Render(content)
}

func (fsWriteComponent) Response(_ Deps, resp map[string]any) string {
	return responseOrJSON(resp, ToolStatus(resp, "path"))
}

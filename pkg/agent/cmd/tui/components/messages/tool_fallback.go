package messages

// fallbackTool preserves unknown call and response data without requiring a
// tool-specific component.
type fallbackTool struct{ toolState }

func newFallbackTool(ctx ToolContext) ToolComponent { return &fallbackTool{toolState{ctx: ctx}} }

func (t *fallbackTool) View() string { return renderTool(t.ctx, t) }

func (t *fallbackTool) Call(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	return ToolJSON(args)
}

func (t *fallbackTool) Response(response map[string]any) string { return ToolJSON(response) }

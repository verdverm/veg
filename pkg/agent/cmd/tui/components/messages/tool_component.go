package messages

import (
	"charm.land/lipgloss/v2"
	"google.golang.org/genai"
)

// ToolContext is the complete input to a tool component. The component owns
// batching, progress, verbosity, and the layout of its call and response.
type ToolContext struct {
	Deps        Deps
	Style       lipgloss.Style
	Call        *genai.FunctionCall
	Response    *genai.FunctionResponse
	Interrupted bool
}

// ToolComponent is one self-contained tool call/response part.
type ToolComponent interface {
	View() string
	ToolCall() *genai.FunctionCall
	ToolResponse() *genai.FunctionResponse
}

// ToolFactory constructs the component for one tool invocation.
type ToolFactory func(ToolContext) ToolComponent

var toolRegistry = map[string]ToolFactory{
	"exec":         newExecTool,
	"fs_read":      newFSReadTool,
	"fs_write":     newFSWriteTool,
	"fs_edit":      newFSEditTool,
	"fs_list":      newFSListTool,
	"fs_glob":      newFSGlobTool,
	"fs_grep":      newFSGrepTool,
	"fs_del":       newFSDelTool,
	"fs_mkdir":     newFSMkdirTool,
	"fs_rename":    newFSRenameTool,
	"fs_copy":      newFSCopyTool,
	"cache_put":    newCachePutTool,
	"cache_write":  newCacheWriteTool,
	"cache_remove": newCacheRemoveTool,
	"cache_edit":   newCacheEditTool,
}

// NewTool constructs the dedicated component for a call. A missing call is
// valid for a response whose request is not present in session history.
func NewTool(ctx ToolContext) ToolComponent {
	name := ""
	if ctx.Call != nil {
		name = ctx.Call.Name
	} else if ctx.Response != nil {
		name = ctx.Response.Name
	}
	if factory, ok := toolRegistry[name]; ok {
		return factory(ctx)
	}
	return newFallbackTool(ctx)
}

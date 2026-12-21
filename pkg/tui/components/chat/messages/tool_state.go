package messages

import "google.golang.org/genai"

// toolState is embedded by concrete tools to retain their invocation.
type toolState struct{ ctx ToolContext }

func (t *toolState) ToolCall() *genai.FunctionCall         { return t.ctx.Call }
func (t *toolState) ToolResponse() *genai.FunctionResponse { return t.ctx.Response }

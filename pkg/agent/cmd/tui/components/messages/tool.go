package messages

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"google.golang.org/genai"
)

// Tool is the contract every per-tool component implements in its own file.
// A tool receives both the call and the response and makes its own body
// rendering choices; the shared frame in this file handles markers, the name
// bar, batch pairing, and verbosity around it.
type Tool interface {
	// Name is the function-call name this component renders.
	Name() string
	// Call renders the body for one request's arguments (unbatched by the
	// frame), shown after "┃name:".
	Call(d Deps, args map[string]any) string
	// Response renders the body for one settled result; "" falls back to
	// the raw JSON of the result.
	Response(d Deps, resp map[string]any) string
}

// ToolPart is the Part for one tool call paired with its response. The
// Message builds one per function call (or orphan response) and forwards
// messages to it. Per-tool body rendering is delegated to the Tool value.
type ToolPart struct {
	deps   Deps
	styles Styles
	tool   Tool

	call        *genai.FunctionCall
	response    *genai.FunctionResponse
	interrupted bool

	// progress carries live per-entry status strings while the call runs.
	progress map[int]string

	width    int
	rendered string
}

// NewTool builds a tool part for a call and its response. Either may be nil:
// the response while pending, the call when the response arrived alone.
func NewTool(deps Deps, styles Styles, call *genai.FunctionCall, response *genai.FunctionResponse) *ToolPart {
	name := ""
	if call != nil {
		name = call.Name
	} else if response != nil {
		name = response.Name
	}
	return &ToolPart{
		deps:     deps,
		styles:   styles,
		tool:     Lookup(name),
		call:     call,
		response: response,
		width:    1,
	}
}

// Name returns the tool's function name.
func (t *ToolPart) Name() string { return t.tool.Name() }

// SetCall updates the call (streaming may replace it under the same ID).
func (t *ToolPart) SetCall(c *genai.FunctionCall) {
	t.call = c
	t.rendered = ""
}

// SetResponse attaches the response once it arrives (it lands in a later
// event than the call).
func (t *ToolPart) SetResponse(r *genai.FunctionResponse) {
	t.response = r
	t.rendered = ""
}

// SetInterrupted marks the call as interrupted before it settled.
func (t *ToolPart) SetInterrupted() {
	t.interrupted = true
	t.rendered = ""
}

// SetStyles applies a theme.
func (t *ToolPart) SetStyles(s Styles) {
	t.styles = s
	t.rendered = ""
}

// SetDeps refreshes the shell state the part reads.
func (t *ToolPart) SetDeps(d Deps) {
	t.deps = d
	t.rendered = ""
}

// SetWidth lays the part out for the given width.
func (t *ToolPart) SetWidth(w int) {
	t.width = w
	t.rendered = ""
}

// Init carries no startup work.
func (t *ToolPart) Init() tea.Cmd { return nil }

// Update handles the messages that change this part's output; anything else
// is ignored. ProgressMsg for another call ID is not this part's business.
func (t *ToolPart) Update(msg tea.Msg) (Part, tea.Cmd) {
	switch msg := msg.(type) {
	case StatusMsg, VerbosityMsg, ClockMsg:
		// The shell pushes fresh closures through SetDeps; only invalidate.
		t.rendered = ""
	case ProgressMsg:
		if t.call == nil || msg.CallID != t.call.ID {
			return t, nil
		}
		if t.progress == nil {
			t.progress = make(map[int]string)
		}
		t.progress[msg.Index] = msg.Status
		t.rendered = ""
	}
	return t, nil
}

// Signature covers the inputs the frame and the tool body depend on.
func (t *ToolPart) Signature() string {
	return fmt.Sprintf("%s|%d|%d|%d|%t|%t", t.tool.Name(), t.width, t.deps.ToolVerbosity,
		t.deps.ThoughtVerbosity, t.interrupted, t.response != nil)
}

// View renders the call with its paired response, cached until an input
// changes.
func (t *ToolPart) View() string {
	if t.rendered == "" {
		t.rendered = t.render()
	}
	return t.rendered
}

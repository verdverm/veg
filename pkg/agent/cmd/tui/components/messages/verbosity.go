package messages

// ToolVerbosity cycles the detail a tool call renders at: compact hides the
// response, preview truncates it, full shows it whole.
type ToolVerbosity int

const (
	ToolVerbosityCompact ToolVerbosity = iota
	ToolVerbosityPreview
	ToolVerbosityFull
)

// Next cycles to the next verbosity level.
func (v ToolVerbosity) Next() ToolVerbosity {
	return (v + 1) % 3
}

// ThoughtVerbosity cycles the detail a thought renders at: line counts only,
// a preview of its tail, or the full text.
type ThoughtVerbosity int

const (
	ThoughtVerbosityLine ThoughtVerbosity = iota
	ThoughtVerbosityPreview
	ThoughtVerbosityFull
)

// Next cycles to the next verbosity level.
func (v ThoughtVerbosity) Next() ThoughtVerbosity {
	return (v + 1) % 3
}

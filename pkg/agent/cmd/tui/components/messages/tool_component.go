package messages

import (
	tea "charm.land/bubbletea/v2"
	"google.golang.org/genai"
)

// Tool is the component contract every tool call renders through. Each tool
// owns a fully separate component: it receives its call and response through
// Update, holds its own render state, and composes its own View output.
// The shell constructs one per transcript occurrence from New and feeds it
// events through Update.
type Tool interface {
	tea.Model
	SetWidth(width int)
	SetSpinner(spinner func() string)
	SetVerbosity(tool ToolVerbosity, thought ThoughtVerbosity)
	Render() string
}

// CallMsg feeds a function call into a tool component.
type CallMsg struct {
	Call *genai.FunctionCall
}

// ResponseMsg feeds the paired result into a tool component. Entries are
// positional: entry i pairs with result i for batched calls.
type ResponseMsg struct {
	Response *genai.FunctionResponse
}

// ProgressMsg updates live progress status for one batched entry index.
type ProgressMsg struct {
	Index  int
	Status string
}

// InterruptMsg marks the call interrupted mid-flight.
type InterruptMsg struct{}

// fallbackSpinner is the in-flight glyph when the shell sets no spinner.
const fallbackSpinner = "\u280b"

// entry is one logical line-group of a component's render: the call body and
// the settled response body.
type entry struct {
	name     string
	callBody string
	respBody []string
	settled  bool
	failed   bool
	progress string
}

// toolBase carries the state every tool component starts from. It is
// plumbing only: names, window, verbosity toggles, spinner, entries. Every
// rendering decision happens inside the concrete component's own View.
type toolBase struct {
	name             string
	width            int
	spinnerFn        func() string
	toolVerbosity    ToolVerbosity
	thoughtVerbosity ThoughtVerbosity
	interrupted      bool
	entries          []*entry
}

func (b *toolBase) SetWidth(width int) { b.width = width }

func (b *toolBase) SetSpinner(spinner func() string) { b.spinnerFn = spinner }

func (b *toolBase) SetVerbosity(tool ToolVerbosity, thought ThoughtVerbosity) {
	b.toolVerbosity = tool
	b.thoughtVerbosity = thought
}

// spinner is the current in-flight glyph.
func (b *toolBase) spinner() string {
	if b.spinnerFn != nil {
		return b.spinnerFn()
	}
	return fallbackSpinner
}

// ensureEntries grows the entry slice so entry i exists.
func (b *toolBase) ensureEntries(i int) {
	for len(b.entries) <= i {
		b.entries = append(b.entries, &entry{name: b.name})
	}
}

// absorbRequests expands a batched call's requests into empty entries.
func (b *toolBase) absorbRequests(args map[string]any) {
	requests, ok := ToolObjects(args["requests"])
	if !ok || len(requests) == 0 {
		return
	}
	b.entries = nil
	b.ensureEntries(len(requests) - 1)
}

// settle records a settled result's outcome flags onto entry i.
func (b *toolBase) settle(i int, result map[string]any) {
	b.ensureEntries(i)
	e := b.entries[i]
	e.settled = true
	status := ToolString(result["status"])
	e.failed = (status != "" && status != "ok" && status != "success") || ToolString(result["error"]) != ""
	if code, ok := ToolNumber(result["exitCode"]); ok && code != 0 {
		e.failed = true
	}
}

// resultsOf decodes a batched result list, reporting whether it was one.
func resultsOf(response map[string]any) ([]map[string]any, bool) {
	results, ok := ToolObjects(response["results"])
	return results, ok && len(results) > 0
}

// New constructs the component registered for name; unknown tools get the
// generic fallback.
func New(name string) Tool {
	switch name {
	case "exec":
		return NewExecComponent()
	case "fs_read":
		return NewFsReadComponent()
	case "fs_write":
		return NewFsWriteComponent()
	case "fs_edit":
		return NewFsEditComponent()
	case "fs_list":
		return NewFsListComponent()
	case "fs_glob":
		return NewFsGlobComponent()
	case "fs_grep":
		return NewFsGrepComponent()
	case "fs_del":
		return NewFsDelComponent()
	case "fs_mkdir":
		return NewFsMkdirComponent()
	case "fs_rename":
		return NewFsRenameComponent()
	case "fs_copy":
		return NewFsCopyComponent()
	case "cache_put", "cache_write", "cache_remove", "cache_edit":
		return NewCacheComponent(name)
	}
	return NewToolComponent(name)
}

package views

import (
	"iter"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/messages"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func TestToolCallBatchedRequests(t *testing.T) {
	args := map[string]any{
		"requests": []struct {
			Script string `json:"script"`
		}{{Script: "printf hello"}},
	}

	call := &genai.FunctionCall{Name: "exec", Args: args}
	got := ansi.Strip(messages.ToolEntry(messages.Deps{}, lipgloss.NewStyle(), call, nil, false))
	if !strings.Contains(got, "`printf hello`") {
		t.Fatalf("ToolEntry() = %q, want it to contain %q", got, "`printf hello`")
	}
}

func TestToolResponseBatchedResults(t *testing.T) {
	response := map[string]any{
		"results": []any{map[string]any{
			"status":   "ok",
			"exitCode": float64(0),
			"stdout":   "hello\n",
			"stderr":   "",
		}},
	}

	call := &genai.FunctionCall{Name: "exec", Args: map[string]any{"script": "printf hello"}}
	resp := &genai.FunctionResponse{Name: "exec", Response: response}
	got := ansi.Strip(messages.ToolEntry(messages.Deps{ToolVerbosity: messages.ToolVerbosityFull}, lipgloss.NewStyle(), call, resp, false))
	// The status rides in the entry's leading marker slot (see
	// TestFormatToolMessageStatusPlacement), not the body: the body leads with
	// the exit code.
	for _, want := range []string{"0", "--- stdout ---", "hello", "--- stderr ---"} {
		if !strings.Contains(got, want) {
			t.Errorf("ToolEntry() = %q, missing %q", got, want)
		}
	}
	if strings.Contains(got, "%!") {
		t.Errorf("ToolEntry() contains fmt diagnostic: %q", got)
	}
}

func TestToolResponseIncludesReadContent(t *testing.T) {
	response := map[string]any{
		"results": []any{map[string]any{
			"path":    "README.md",
			"status":  "ok",
			"content": "# veg\n",
		}},
	}

	call := &genai.FunctionCall{Name: "fs_read", Args: map[string]any{"path": "README.md"}}
	resp := &genai.FunctionResponse{Name: "fs_read", Response: response}
	got := ansi.Strip(messages.ToolEntry(messages.Deps{ToolVerbosity: messages.ToolVerbosityFull}, lipgloss.NewStyle(), call, resp, false))
	if !strings.Contains(got, "README.md") || !strings.Contains(got, ":full") || !strings.Contains(got, "ok") || !strings.Contains(got, "# veg") {
		t.Fatalf("ToolEntry() = %q", got)
	}
}

func TestToolReadRangeAndTruncation(t *testing.T) {
	args := map[string]any{"path": "README.md", "startLine": 10, "endLine": 20}
	call := &genai.FunctionCall{Name: "fs_read", Args: args}
	got := ansi.Strip(messages.ToolEntry(messages.Deps{}, lipgloss.NewStyle(), call, nil, false))
	if !strings.Contains(got, "README.md") || !strings.Contains(got, ":10-20") {
		t.Fatalf("ToolEntry() = %q", got)
	}

	call2 := &genai.FunctionCall{Name: "fs_read", Args: map[string]any{"path": "README.md"}}
	got2 := ansi.Strip(messages.ToolEntry(messages.Deps{}, lipgloss.NewStyle(), call2, nil, false))
	if !strings.Contains(got2, "README.md") || !strings.Contains(got2, ":full") {
		t.Fatalf("ToolEntry() = %q", got2)
	}

	response := map[string]any{"path": "README.md", "status": "ok", "startLine": float64(10), "endLine": float64(20), "truncated": true}
	call3 := &genai.FunctionCall{Name: "fs_read", Args: map[string]any{"path": "README.md", "startLine": 10, "endLine": 20}}
	resp3 := &genai.FunctionResponse{Name: "fs_read", Response: response}
	got3 := ansi.Strip(messages.ToolEntry(messages.Deps{ToolVerbosity: messages.ToolVerbosityFull}, lipgloss.NewStyle(), call3, resp3, false))
	if !strings.Contains(got3, "README.md") || !strings.Contains(got3, ":10-20") || !strings.Contains(got3, "ok") || !strings.Contains(got3, "truncated") {
		t.Fatalf("ToolEntry() = %q", got3)
	}
}

func TestToolBatchEntries(t *testing.T) {
	args := map[string]any{"requests": []any{
		map[string]any{"path": "one.go"},
		map[string]any{"path": "two.go"},
	}}
	call := &genai.FunctionCall{Name: "fs_read", Args: args}
	got := ansi.Strip(messages.ToolEntry(messages.Deps{}, lipgloss.NewStyle(), call, nil, false))
	if !strings.Contains(got, "one.go") || !strings.Contains(got, "two.go") {
		t.Fatalf("ToolEntry() did not render both batched entries: %q", got)
	}
}

func TestRenderMessagesPairsCallAndResponse(t *testing.T) {
	events := testEvents{
		{
			Author: "agent",
			LLMResponse: toolContent("agent", &genai.Part{FunctionCall: &genai.FunctionCall{
				ID: "call-1", Name: "exec", Args: map[string]any{"script": "printf hello"},
			}}),
		},
		{
			Author: "user",
			LLMResponse: toolContent("user", &genai.Part{FunctionResponse: &genai.FunctionResponse{
				ID: "call-1", Name: "exec", Response: map[string]any{"status": "ok", "stdout": "hello"},
			}}),
		},
	}

	msgs := renderMessages(testRenderModel(events, toolVerbosityFull, thoughtVerbosityLine))
	joined := strings.Join(msgs, "\n")
	if !strings.Contains(joined, "printf hello") || !strings.Contains(joined, "hello") {
		t.Fatalf("renderMessages() did not include call and response")
	}
	if strings.Contains(joined, "…") || strings.Contains(joined, iconCheck) && strings.Contains(joined, "pending") {
		t.Fatalf("renderMessages() rendered a completed call as pending")
	}
}

func TestRenderMessagesLeavesPendingCallVisible(t *testing.T) {
	events := testEvents{{
		Author: "agent",
		LLMResponse: toolContent("agent", &genai.Part{FunctionCall: &genai.FunctionCall{
			ID: "call-1", Name: "fs_read", Args: map[string]any{"path": "README.md"},
		}}),
	}}

	msgs := renderMessages(testRenderModel(events, toolVerbosityCompact, thoughtVerbosityLine))
	joined := strings.Join(msgs, "\n")
	if !strings.Contains(joined, "README.md") || strings.Contains(joined, iconCheck) {
		t.Fatalf("renderMessages() did not render the pending call as incomplete")
	}
}

func TestToolVerbosity(t *testing.T) {
	call := &genai.FunctionCall{Name: "exec", Args: map[string]any{"script": "printf hello"}}
	response := &genai.FunctionResponse{Name: "exec", Response: map[string]any{"status": "ok", "stdout": "hello"}}

	compactModel := testRenderModel(nil, toolVerbosityCompact, thoughtVerbosityLine)
	compact := messages.ToolEntry(compactModel.msgDeps(), lipgloss.NewStyle(), call, response, false)
	if strings.Contains(compact, "hello\n") || strings.Contains(compact, "stdout") {
		t.Fatalf("compact output included the tool response")
	}
	fullModel := testRenderModel(nil, toolVerbosityFull, thoughtVerbosityLine)
	full := messages.ToolEntry(fullModel.msgDeps(), lipgloss.NewStyle(), call, response, false)
	if !strings.Contains(full, "stdout") {
		t.Fatalf("full output omitted the tool response")
	}

	if got := toolVerbosityCompact.Next(); got != toolVerbosityPreview {
		t.Fatalf("compact.next() = %v, want preview", got)
	}
	if got := toolVerbosityPreview.Next(); got != toolVerbosityFull {
		t.Fatalf("preview.next() = %v, want full", got)
	}
	if got := toolVerbosityFull.Next(); got != toolVerbosityCompact {
		t.Fatalf("full.next() = %v, want compact", got)
	}
}

func TestPreviewToolOutputTruncates(t *testing.T) {
	output := strings.Repeat("line\n", 20)
	got := messages.PreviewToolOutput(output)
	if strings.Count(got, "line") != 12 || !strings.Contains(got, "output truncated") {
		t.Fatalf("previewToolOutput() did not truncate to 12 lines")
	}
}

func testRenderModel(events testEvents, tools toolVerbosity, thoughts thoughtVerbosity) *Model {
	root := &Model{
		session:          testSession{events: events},
		subwidth:         80,
		toolVerbosity:    tools,
		thoughtVerbosity: thoughts,
		spinner:          spinner.New(spinner.WithSpinner(spinner.Dot)),
	}
	root.chat = &chatModel{}
	return root
}

type testEvents []*session.Event

func (e testEvents) All() iter.Seq[*session.Event] { return slices.Values(e) }
func (e testEvents) Len() int                      { return len(e) }
func (e testEvents) At(i int) *session.Event       { return e[i] }

type testSession struct {
	events testEvents
}

func (s testSession) ID() string                { return "session" }
func (s testSession) AppName() string           { return "app" }
func (s testSession) UserID() string            { return "user" }
func (s testSession) State() session.State      { return nil }
func (s testSession) Events() session.Events    { return s.events }
func (s testSession) LastUpdateTime() time.Time { return time.Time{} }

func toolContent(role string, part *genai.Part) model.LLMResponse {
	return model.LLMResponse{Content: &genai.Content{Role: role, Parts: []*genai.Part{part}}}
}

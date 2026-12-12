package views

import (
	"iter"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/lipgloss/v2"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/messages"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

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
	compact := messages.ToolCall(compactModel.msgDeps(), lipgloss.NewStyle(), call, response, false)
	if strings.Contains(compact, "hello\n") || strings.Contains(compact, "stdout") {
		t.Fatalf("compact output included the tool response")
	}
	fullModel := testRenderModel(nil, toolVerbosityFull, thoughtVerbosityLine)
	full := messages.ToolCall(fullModel.msgDeps(), lipgloss.NewStyle(), call, response, false)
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

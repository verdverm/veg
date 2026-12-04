package tui

import (
	"iter"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/lipgloss/v2"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func TestFormatToolCallBatchedRequests(t *testing.T) {
	args := map[string]any{
		"requests": []struct {
			Script string `json:"script"`
		}{{Script: "printf hello"}},
	}

	got := formatToolCall("exec", args)
	if got != "`printf hello`" {
		t.Fatalf("formatToolCall() = %q, want %q", got, "`printf hello`")
	}
}

func TestFormatToolResponseBatchedResults(t *testing.T) {
	response := map[string]any{
		"results": []any{map[string]any{
			"status":   "ok",
			"exitCode": float64(0),
			"stdout":   "hello\n",
			"stderr":   "",
		}},
	}

	got := formatToolResponse("exec", response)
	for _, want := range []string{"ok 0", "--- stdout ---", "hello", "--- stderr ---"} {
		if !strings.Contains(got, want) {
			t.Errorf("formatToolResponse() = %q, missing %q", got, want)
		}
	}
	if strings.Contains(got, "%!") {
		t.Errorf("formatToolResponse() contains fmt diagnostic: %q", got)
	}
}

func TestFormatToolResponseIncludesReadContent(t *testing.T) {
	response := map[string]any{
		"results": []any{map[string]any{
			"path":    "README.md",
			"status":  "ok",
			"content": "# veg\n",
		}},
	}

	got := formatToolResponse("fs_read", response)
	if got != "README.md"+toolInfoStyle.Render(":full")+" ok\n# veg\n" {
		t.Fatalf("formatToolResponse() = %q", got)
	}
}

func TestFormatToolReadRangeAndTruncation(t *testing.T) {
	args := map[string]any{"path": "README.md", "startLine": 10, "endLine": 20}
	if got := formatToolCall("fs_read", args); got != "README.md"+toolInfoStyle.Render(":10-20") {
		t.Fatalf("formatToolCall() = %q", got)
	}
	if got := formatToolCall("fs_read", map[string]any{"path": "README.md"}); got != "README.md"+toolInfoStyle.Render(":full") {
		t.Fatalf("formatToolCall() = %q", got)
	}

	response := map[string]any{"path": "README.md", "status": "ok", "startLine": float64(10), "endLine": float64(20), "truncated": true}
	got := formatToolResponse("fs_read", response)
	if !strings.Contains(got, "README.md"+toolInfoStyle.Render(":10-20")+" ok truncated") {
		t.Fatalf("formatToolResponse() = %q", got)
	}
}

func TestFormatToolWriteAndEditInfo(t *testing.T) {
	write := formatToolCall("fs_write", map[string]any{"path": "README.md", "content": "one\ntwo\nthree"})
	if want := "README.md" + toolInfoStyle.Render(":3"); write != want {
		t.Fatalf("formatToolCall(fs_write) = %q, want %q", write, want)
	}

	edit := formatToolCall("fs_edit", map[string]any{
		"path":  "README.md",
		"edits": []any{map[string]any{"old": "one\ntwo\n", "new": "one\nthree\nfour\n"}},
	})
	if want := "README.md" + toolInfoStyle.Render(":+2/-1"); edit != want {
		t.Fatalf("formatToolCall(fs_edit) = %q, want %q", edit, want)
	}
}

func TestFormatToolBatchIndentation(t *testing.T) {
	args := map[string]any{"requests": []any{
		map[string]any{"path": "one.go"},
		map[string]any{"path": "two.go"},
	}}
	got := formatToolCall("fs_read", args)
	if !strings.Contains(got, "\n"+toolEntryIndent("fs_read")+"two.go") {
		t.Fatalf("formatToolCall() did not align the second request: %q", got)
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
	if len(msgs) != 1 {
		t.Fatalf("renderMessages() returned %d messages, want 1", len(msgs))
	}
	if !strings.Contains(msgs[0], "printf hello") || !strings.Contains(msgs[0], "hello") {
		t.Fatalf("renderMessages() did not include call and response")
	}
	if strings.Contains(msgs[0], "...") {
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
	if len(msgs) != 1 || !strings.Contains(msgs[0], "README.md") || strings.Contains(msgs[0], iconCheck) {
		t.Fatalf("renderMessages() did not render the pending call as incomplete")
	}
}

func TestToolVerbosity(t *testing.T) {
	call := &genai.FunctionCall{Name: "exec", Args: map[string]any{"script": "printf hello"}}
	response := &genai.FunctionResponse{Name: "exec", Response: map[string]any{"status": "ok", "stdout": "hello"}}

	compactModel := testRenderModel(nil, toolVerbosityCompact, thoughtVerbosityLine)
	compact := formatToolMessage(compactModel, lipgloss.NewStyle(), call, response)
	if strings.Contains(compact, "hello\n") || strings.Contains(compact, "stdout") {
		t.Fatalf("compact output included the tool response")
	}
	fullModel := testRenderModel(nil, toolVerbosityFull, thoughtVerbosityLine)
	full := formatToolMessage(fullModel, lipgloss.NewStyle(), call, response)
	if !strings.Contains(full, "stdout") {
		t.Fatalf("full output omitted the tool response")
	}

	if got := toolVerbosityCompact.next(); got != toolVerbosityPreview {
		t.Fatalf("compact.next() = %v, want preview", got)
	}
	if got := toolVerbosityPreview.next(); got != toolVerbosityFull {
		t.Fatalf("preview.next() = %v, want full", got)
	}
	if got := toolVerbosityFull.next(); got != toolVerbosityCompact {
		t.Fatalf("full.next() = %v, want compact", got)
	}
}

func TestThoughtVerbosity(t *testing.T) {
	text := "one\ntwo\nthree"
	line := formatThoughtMessage(testRenderModel(nil, toolVerbosityCompact, thoughtVerbosityLine), text, false)
	if !strings.Contains(line, "thinking... 3 lines") || strings.Contains(line, "one") {
		t.Fatalf("line thought rendering = %q", line)
	}
	full := formatThoughtMessage(testRenderModel(nil, toolVerbosityCompact, thoughtVerbosityFull), text, false)
	if !strings.Contains(full, "one\ntwo\nthree") {
		t.Fatalf("full thought rendering = %q", full)
	}
	preview := formatThoughtMessage(testRenderModel(nil, toolVerbosityCompact, thoughtVerbosityPreview), "01\n02\n03\n04\n05\n06\n07\n08\n09\n10\n11\n12", false)
	if strings.Contains(preview, "01") || strings.Contains(preview, "02") || !strings.Contains(preview, "03\n04\n05\n06\n07\n08\n09\n10\n11\n12") {
		t.Fatalf("preview thought rendering = %q", preview)
	}
}

func TestFSWriteContentVerbosity(t *testing.T) {
	call := &genai.FunctionCall{Name: "fs_write", Args: map[string]any{"path": "notes.txt", "content": "one\ntwo\nthree"}}
	line := formatToolMessage(testRenderModel(nil, toolVerbosityCompact, thoughtVerbosityLine), lipgloss.NewStyle(), call, nil)
	if !strings.Contains(line, "notes.txt") || !strings.Contains(line, ":3") || strings.Contains(line, "one") {
		t.Fatalf("line fs_write rendering = %q", line)
	}
	full := formatToolMessage(testRenderModel(nil, toolVerbosityCompact, thoughtVerbosityFull), lipgloss.NewStyle(), call, nil)
	if !strings.Contains(full, "one\ntwo\nthree") || !strings.Contains(full, "notes.txt") {
		t.Fatalf("full pending fs_write rendering = %q", full)
	}
}

func TestPreviewToolOutputTruncates(t *testing.T) {
	output := strings.Repeat("line\n", 20)
	got := previewToolOutput(output)
	if strings.Count(got, "line") != 12 || !strings.Contains(got, "output truncated") {
		t.Fatalf("previewToolOutput() did not truncate to 12 lines")
	}
}

func testRenderModel(events testEvents, tools toolVerbosity, thoughts thoughtVerbosity) *Model {
	return &Model{
		session:          testSession{events: events},
		subwidth:         80,
		toolVerbosity:    tools,
		thoughtVerbosity: thoughts,
		spinner:          spinner.New(spinner.WithSpinner(spinner.Dot)),
	}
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

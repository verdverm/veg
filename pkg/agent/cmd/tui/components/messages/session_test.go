package messages

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"google.golang.org/genai"
)

func TestToolMarkers(t *testing.T) {
	deps := testDeps(ToolVerbosityFull, ThoughtVerbosityLine)
	call := &genai.FunctionCall{ID: "c1", Name: "exec", Args: map[string]any{"script": "echo hi"}}

	if got := plain(NewTool(deps, deps.Styles, call, nil).View()); !strings.HasPrefix(got, "…") {
		t.Fatalf("pending entry missing leading spinner:\n%q", got)
	}
	ok := &genai.FunctionResponse{ID: "c1", Name: "exec", Response: map[string]any{"status": "ok", "exitCode": float64(0), "stdout": "hi\n"}}
	if got := plain(NewTool(deps, deps.Styles, call, ok).View()); !strings.HasPrefix(got, IconCheck) {
		t.Fatalf("settled entry missing leading check:\n%q", got)
	}
	failed := &genai.FunctionResponse{ID: "c1", Name: "exec", Response: map[string]any{"status": "ok", "exitCode": float64(1)}}
	if got := plain(NewTool(deps, deps.Styles, call, failed).View()); !strings.HasPrefix(got, IconCross) {
		t.Fatalf("failed entry missing leading cross:\n%q", got)
	}
	interrupted := NewTool(deps, deps.Styles, call, nil)
	interrupted.SetInterrupted()
	if got := plain(interrupted.View()); !strings.HasPrefix(got, IconBang) {
		t.Fatalf("interrupted entry missing leading bang:\n%q", got)
	}
}

func TestToolVerbosityHidesAndTruncatesResponse(t *testing.T) {
	call := &genai.FunctionCall{Name: "exec", Args: map[string]any{"script": "printf hello"}}
	resp := &genai.FunctionResponse{Name: "exec", Response: map[string]any{"status": "ok", "stdout": strings.Repeat("line\n", 20)}}

	compact := NewTool(testDeps(ToolVerbosityCompact, ThoughtVerbosityLine), DefaultStyles(true), call, resp)
	if got := plain(compact.View()); strings.Contains(got, "line") {
		t.Fatalf("compact output included the response: %q", got)
	}
	preview := NewTool(testDeps(ToolVerbosityPreview, ThoughtVerbosityLine), DefaultStyles(true), call, resp)
	if got := plain(preview.View()); strings.Count(got, "line\n") > 11 || !strings.Contains(got, "output truncated") {
		t.Fatalf("preview did not truncate the response:\n%s", got)
	}
	full := NewTool(testDeps(ToolVerbosityFull, ThoughtVerbosityLine), DefaultStyles(true), call, resp)
	if got := plain(full.View()); strings.Count(got, "line") != 20 {
		t.Fatalf("full output truncated the response:\n%s", got)
	}
}

func TestThinkingVerbosity(t *testing.T) {
	text := strings.Repeat("thought\n", 20)
	line := NewThinking(testDeps(ToolVerbosityFull, ThoughtVerbosityLine), DefaultStyles(true), text)
	if got := plain(line.View()); strings.Contains(got, "thought") || !strings.Contains(got, "20 lines") {
		t.Fatalf("line verbosity = %q", got)
	}
	preview := NewThinking(testDeps(ToolVerbosityFull, ThoughtVerbosityPreview), DefaultStyles(true), text)
	if got := plain(preview.View()); strings.Count(got, "thought") != 10 {
		t.Fatalf("preview verbosity = %q", got)
	}
	full := NewThinking(testDeps(ToolVerbosityFull, ThoughtVerbosityFull), DefaultStyles(true), text)
	if got := plain(full.View()); strings.Count(got, "thought") != 20 {
		t.Fatalf("full verbosity = %q", got)
	}
}

func TestMessagePairsResponseAndRerenders(t *testing.T) {
	deps := testDeps(ToolVerbosityFull, ThoughtVerbosityLine)
	call := &genai.Part{FunctionCall: &genai.FunctionCall{ID: "c1", Name: "exec", Args: map[string]any{"script": "echo hi"}}}
	m := NewMessage(deps, &Event{ID: "e1", Author: "agent", Content: &genai.Content{Parts: []*genai.Part{call}}})
	m.SetWidth(80)
	first := m.View()
	if strings.Contains(first, IconCheck+" ┃exec") {
		t.Fatalf("pending tool call rendered as settled:\n%s", first)
	}

	// Same event ID, response now paired in place: the view must change.
	m.SetEvent(&Event{ID: "e1", Author: "agent", Content: &genai.Content{Parts: []*genai.Part{call, {
		FunctionResponse: &genai.FunctionResponse{ID: "c1", Name: "exec", Response: map[string]any{"status": "ok", "exitCode": float64(0), "stdout": "hi"}},
	}}}})
	if got := m.View(); got == first || !strings.Contains(ansi.Strip(got), "hi") {
		t.Fatalf("message did not re-render with the paired response:\n%s", got)
	}

	// An unchanged event at an unchanged width serves the cached view.
	if m.View() != m.View() {
		t.Fatal("cached view changed between renders")
	}
}

func TestSessionPairsAcrossEventsAndLocatesUserText(t *testing.T) {
	deps := testDeps(ToolVerbosityFull, ThoughtVerbosityLine)
	s := NewSession(deps)
	s.SetWidth(80)
	s.SetEvents([]*Event{
		{ID: "u1", Author: "user", Content: &genai.Content{Parts: []*genai.Part{{Text: "copy me"}}}},
		{ID: "a1", Author: "agent", Content: &genai.Content{Parts: []*genai.Part{{
			FunctionCall: &genai.FunctionCall{ID: "c1", Name: "exec", Args: map[string]any{"script": "echo hi"}},
		}}}},
		{ID: "r1", Author: "user", Content: &genai.Content{Parts: []*genai.Part{{
			FunctionResponse: &genai.FunctionResponse{ID: "c1", Name: "exec", Response: map[string]any{"status": "ok", "exitCode": float64(0), "stdout": "hi"}},
		}}}},
	})

	joined := ansi.Strip(s.String())
	if !strings.Contains(joined, "copy me") || !strings.Contains(joined, "echo hi") || !strings.Contains(joined, "hi") {
		t.Fatalf("transcript missing content:\n%s", joined)
	}
	// The response is folded into the call's part, so the transcript still
	// has three events but only the call's part shows the response body.
	if got := len(s.Messages()); got != 3 {
		t.Fatalf("Messages() = %d, want 3", got)
	}
	if got := s.UserTextAt(1); got != "copy me" {
		t.Fatalf("UserTextAt(1) = %q, want %q", got, "copy me")
	}
	if got := s.UserTextAt(len(s.Messages()[0].Lines()) + 2); got != "" {
		t.Fatalf("UserTextAt in agent output = %q, want empty", got)
	}
}

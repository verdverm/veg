package messages

// Golden render tests for the message components. The components are read-only,
// so a fixture is just a slice of events plus a width: the same inputs always
// produce the same lines. Fixtures use fixed IDs and fixed timestamps, and
// goldentest.Normalize strips styling, so the goldens pin layout and text
// rather than colors.
//
// Update with: go test ./pkg/tui/components/chat/messages -update

import (
	"strings"
	"testing"
	"time"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// fixtureTime is the fixed clock every event is stamped with, so elapsed-time
// and turn information is stable.
var fixtureTime = time.Date(2025, 3, 4, 3, 4, 0, 0, time.UTC)

func at(seconds int) time.Time { return fixtureTime.Add(time.Duration(seconds) * time.Second) }

func userEvent(id, text string, ts time.Time) *session.Event {
	return &session.Event{
		ID: id, Author: "user", Timestamp: ts, InvocationID: "inv-1",
		LLMResponse: model.LLMResponse{
			Content: &genai.Content{Parts: []*genai.Part{{Text: text}}},
		},
	}
}

func agentEvent(id string, ts time.Time, parts ...*genai.Part) *session.Event {
	return &session.Event{
		ID: id, Author: "agent", Timestamp: ts, InvocationID: "inv-1",
		LLMResponse: model.LLMResponse{Content: &genai.Content{Parts: parts}},
	}
}

// fixtureConversation is the mock session the whole-history goldens render: a
// prompt, a thought, a tool call and its response, and a final answer.
func fixtureConversation() []*session.Event {
	return []*session.Event{
		userEvent("e1", "start from the plan and land step 1", at(0)),
		agentEvent("e2", at(1), &genai.Part{Thought: true, Text: "reading the plan\nchecking the route table"}),
		agentEvent("e3", at(2),
			&genai.Part{FunctionCall: &genai.FunctionCall{ID: "call-1", Name: "fs_read", Args: map[string]any{"path": "docs/plan.md"}}},
			&genai.Part{FunctionCall: &genai.FunctionCall{ID: "call-2", Name: "fs_write", Args: map[string]any{"path": "pkg/tui/core/route.go", "content": "package core\n\nfunc Route() {}\n"}}},
		),
		&session.Event{
			ID: "e4", Author: "user", Timestamp: at(3), InvocationID: "inv-1",
			LLMResponse: model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{
				{FunctionResponse: &genai.FunctionResponse{ID: "call-1", Name: "fs_read", Response: map[string]any{"path": "docs/plan.md", "startLine": float64(1), "endLine": float64(20), "content": "step 1: route table\nstep 2: chrome"}}},
				{FunctionResponse: &genai.FunctionResponse{ID: "call-2", Name: "fs_write", Response: map[string]any{"path": "pkg/tui/core/route.go", "status": "ok"}}},
			}}},
		},
		agentEvent("e5", at(4), &genai.Part{Text: "route table and resolver are in; chrome next"}),
	}
}

func deps(opts ...func(*Deps)) Deps {
	d := Deps{
		Theme:            core.DefaultTheme(),
		ToolVerbosity:    ToolVerbosityFull,
		ThoughtVerbosity: ThoughtVerbosityFull,
	}
	for _, opt := range opts {
		opt(&d)
	}
	return d
}

func render(events []*session.Event, d Deps, width int) string {
	s := NewSession()
	lines := s.View(SessionContext{Events: events, Deps: d, Width: width, Summaries: map[int]string{}})
	return strings.Join(lines, "\n")
}

// TestMessageComponentGoldens renders each message component in isolation and
// the whole conversation together, so a layout change to one part shows up in
// its own golden rather than only in the combined one.
func TestMessageComponentGoldens(t *testing.T) {
	cases := []struct {
		name     string
		events   []*session.Event
		width    int
		opts     []func(*Deps)
		contains []string
	}{
		{
			name:     "user_prompt",
			events:   []*session.Event{userEvent("e1", "keep the header measured, never hardcoded", at(0))},
			width:    60,
			contains: []string{"keep the header measured"},
		},
		{
			name:     "agent_text",
			events:   []*session.Event{agentEvent("e1", at(0), &genai.Part{Text: "route table and resolver are in; chrome next"})},
			width:    60,
			contains: []string{"route table and resolver"},
		},
		{
			name:     "agent_markdown",
			events:   []*session.Event{agentEvent("e1", at(0), &genai.Part{Text: "## summary\n\n- added the *route table*\n- kept `chrome` measured"})},
			width:    60,
			contains: []string{"summary", "route table"},
		},
		{
			name:     "thinking_line_verbosity",
			events:   []*session.Event{agentEvent("e1", at(0), &genai.Part{Thought: true, Text: "reading the plan\nchecking the route table"})},
			width:    60,
			opts:     []func(*Deps){func(d *Deps) { d.ThoughtVerbosity = ThoughtVerbosityLine }},
			contains: []string{"thinking... 2 lines"},
		},
		{
			name:     "thinking_full_verbosity",
			events:   []*session.Event{agentEvent("e1", at(0), &genai.Part{Thought: true, Text: "reading the plan\nchecking the route table"})},
			width:    60,
			opts:     []func(*Deps){func(d *Deps) { d.ThoughtVerbosity = ThoughtVerbosityFull }},
			contains: []string{"thinking...", "checking the route table"},
		},
		{
			name: "tool_fs_read",
			events: []*session.Event{
				agentEvent("e1", at(0), &genai.Part{FunctionCall: &genai.FunctionCall{ID: "call-1", Name: "fs_read", Args: map[string]any{"path": "docs/plan.md"}}}),
			},
			width:    60,
			contains: []string{"fs_read", "docs/plan.md"},
		},
		{
			name: "tool_fs_read_with_response",
			events: []*session.Event{
				agentEvent("e1", at(0), &genai.Part{FunctionCall: &genai.FunctionCall{ID: "call-1", Name: "fs_read", Args: map[string]any{"path": "docs/plan.md"}}}),
				&session.Event{
					ID: "e2", Author: "user", Timestamp: at(1), InvocationID: "inv-1",
					LLMResponse: model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{
						{FunctionResponse: &genai.FunctionResponse{ID: "call-1", Name: "fs_read", Response: map[string]any{"path": "docs/plan.md", "startLine": float64(1), "endLine": float64(20), "content": "step 1: route table"}}},
					}}},
				},
			},
			width:    60,
			contains: []string{"fs_read", "step 1: route table"},
		},
		{
			name: "tool_exec",
			events: []*session.Event{
				agentEvent("e1", at(0), &genai.Part{FunctionCall: &genai.FunctionCall{ID: "call-1", Name: "exec", Args: map[string]any{"script": "printf hello"}}}),
				&session.Event{
					ID: "e2", Author: "user", Timestamp: at(1), InvocationID: "inv-1",
					LLMResponse: model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{
						{FunctionResponse: &genai.FunctionResponse{ID: "call-1", Name: "exec", Response: map[string]any{"exitCode": float64(0), "stdout": "hello", "stderr": ""}}},
					}}},
				},
			},
			width:    60,
			contains: []string{"exec", "printf hello", "stdout", "hello"},
		},
		{
			name: "tool_fs_write",
			events: []*session.Event{
				agentEvent("e1", at(0), &genai.Part{FunctionCall: &genai.FunctionCall{ID: "call-1", Name: "fs_write", Args: map[string]any{"path": "pkg/tui/core/route.go", "content": "package core\n\nfunc Route() {}\n"}}}),
			},
			width:    60,
			contains: []string{"fs_write", "pkg/tui/core/route.go"},
		},
		{
			name: "tool_fallback",
			events: []*session.Event{
				agentEvent("e1", at(0), &genai.Part{FunctionCall: &genai.FunctionCall{ID: "call-1", Name: "mystery_tool", Args: map[string]any{"alpha": "one"}}}),
			},
			width:    60,
			contains: []string{"mystery_tool", "alpha"},
		},
		{
			name:     "conversation",
			events:   fixtureConversation(),
			width:    60,
			contains: []string{"start from the plan", "route table and resolver are in", "docs/plan.md"},
		},
		{
			name:     "conversation_wide",
			events:   fixtureConversation(),
			width:    100,
			contains: []string{"start from the plan", "route table and resolver are in"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			content := goldentest.Normalize(render(tc.events, deps(tc.opts...), tc.width))
			for _, want := range tc.contains {
				if !strings.Contains(content, want) {
					t.Errorf("%s is missing %q — the fixture did not render:\n%s", tc.name, want, content)
				}
			}
			goldentest.RequireEqual(t, tc.name, content)
		})
	}
}

// TestInfoLineGolden pins the per-message info line, which carries the marker,
// environment, usage, elapsed time, turn counters, and cost.
func TestInfoLineGolden(t *testing.T) {
	events := []*session.Event{
		userEvent("e1", "say something", at(0)),
		agentEvent("e2", at(2), &genai.Part{Text: "done"}),
	}
	events[1].UsageMetadata = &genai.GenerateContentResponseUsageMetadata{
		PromptTokenCount: 1200, CachedContentTokenCount: 300, CandidatesTokenCount: 450,
	}
	events[1].Actions.StateDelta = map[string]any{"currEnv": "oci://registry/veg-env:debian13"}

	d := deps()
	d.CurrEnv = "oci://registry/veg-env:debian13"
	d.Cost = map[string]string{"e2": "0.0042"}

	got := goldentest.Normalize(AgentMessageInfo(d, events, 1, true))
	if !strings.Contains(got, "cache 300/1.2k") {
		t.Errorf("info line missing usage: %q", got)
	}
	if !strings.Contains(got, "$0.0042") {
		t.Errorf("info line missing cost: %q", got)
	}
	if !strings.Contains(got, "debian13") {
		t.Errorf("info line missing environment: %q", got)
	}
	goldentest.RequireEqual(t, "info_line", got)
}

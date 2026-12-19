package views

import (
	"iter"
	"maps"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/messages"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func TestUnknownViewDoesNotNavigate(t *testing.T) {
	m := &Model{currName: "chat", currIdx: 1}
	m.updateCurrName("missing")
	if m.currName != "chat" || m.currIdx != 1 || !strings.Contains(m.msg, "unknown view") {
		t.Fatalf("unknown navigation changed route: name=%q index=%d msg=%q", m.currName, m.currIdx, m.msg)
	}
}

func TestCurrEnvInvalidatesChatHistoryCache(t *testing.T) {
	events := testEvents{{Author: "agent", LLMResponse: toolContent("agent", &genai.Part{Text: "answer"})}}
	m := testRenderModel(events, toolVerbosityPreview, thoughtVerbosityLine)
	m.currEnv = "first"
	first := strings.Join(renderMessages(m), "\n")
	m.currEnv = "second"
	second := strings.Join(renderMessages(m), "\n")
	if !strings.Contains(first, "first") || !strings.Contains(second, "second") {
		t.Fatalf("environment change left stale output")
	}
}

func TestProcessingKeepsSettledMessageCached(t *testing.T) {
	events := testEvents{{Author: "agent", LLMResponse: toolContent("agent", &genai.Part{Text: "answer"})}}
	m := testRenderModel(events, toolVerbosityPreview, thoughtVerbosityLine)
	first := renderMessages(m)
	m.activePromptID = "active"
	second := renderMessages(m)
	if strings.Join(first, "\n") != strings.Join(second, "\n") {
		t.Fatalf("settled content changed on processing update")
	}
}

func TestFSWriteUsesToolVerbosity(t *testing.T) {
	events := testEvents{{Author: "agent", LLMResponse: toolContent("agent", &genai.Part{FunctionCall: &genai.FunctionCall{
		ID: "write", Name: "fs_write", Args: map[string]any{"path": "file.txt", "content": "payload"},
	}})}}
	for _, tc := range []struct {
		verbosity toolVerbosity
		contains  bool
	}{{toolVerbosityCompact, false}, {toolVerbosityPreview, true}, {toolVerbosityFull, true}} {
		m := testRenderModel(events, tc.verbosity, thoughtVerbosityLine)
		got := ansi.Strip(strings.Join(renderMessages(m), "\n"))
		if strings.Contains(got, "payload") != tc.contains {
			t.Fatalf("verbosity %v: content visibility mismatch:\n%s", tc.verbosity, got)
		}
	}
}

type corruptState map[string]any

func (s corruptState) Get(key string) (any, error)     { return s[key], nil }
func (s corruptState) Set(key string, value any) error { s[key] = value; return nil }
func (s corruptState) All() iter.Seq2[string, any]     { return maps.All(s) }

type corruptSession struct{ testSession }

func (s corruptSession) State() session.State {
	return corruptState{"title": 1, "agent": true, "model": []string{}, "envName": 2, "currEnv": struct{}{}}
}

func TestCorruptStateDoesNotPanic(t *testing.T) {
	m := testRenderModel(nil, toolVerbosityPreview, thoughtVerbosityLine)
	m.AR = nil
	if err := m.setSession(corruptSession{}); err != nil {
		t.Fatal(err)
	}
}

var _ = messages.ToolVerbosityCompact

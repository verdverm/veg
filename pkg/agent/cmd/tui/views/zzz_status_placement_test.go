package views

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/messages"
	"google.golang.org/genai"
)

// TestFormatToolMessageStatusPlacement checks that the pending spinner or
// settled check renders in the indent in front of the tool name, before the
// bar, and not inside the entry body.
func TestFormatToolMessageStatusPlacement(t *testing.T) {
	call := &genai.FunctionCall{ID: "c1", Name: "exec", Args: map[string]any{"script": "echo hi"}}
	m := testRenderModel(nil, toolVerbosityFull, thoughtVerbosityLine)

	pending := ansi.Strip(messages.ToolEntry(m.msgDeps(), funcStyle, call, nil, false))
	if !strings.HasPrefix(pending, strings.TrimSpace(m.spinner.View())) {
		t.Fatalf("pending entry missing leading spinner:\n%q", pending)
	}

	resp := &genai.FunctionResponse{ID: "c1", Name: "exec", Response: map[string]any{"status": "ok", "exitCode": float64(0), "stdout": "hi\n"}}
	settled := ansi.Strip(messages.ToolEntry(m.msgDeps(), funcStyle, call, resp, false))
	if !strings.HasPrefix(settled, iconCheck) {
		t.Fatalf("settled entry missing leading check:\n%q", settled)
	}
	if strings.Contains(settled, " ok \n") {
		t.Fatalf("settled entry repeats the status in the body:\n%q", settled)
	}

	// A failed result renders the cross; an interrupted call the bang.
	failed := &genai.FunctionResponse{ID: "c1", Name: "exec", Response: map[string]any{"status": "ok", "exitCode": float64(1)}}
	if got := ansi.Strip(messages.ToolEntry(m.msgDeps(), funcStyle, call, failed, false)); !strings.HasPrefix(got, iconCross) {
		t.Fatalf("failed entry missing leading cross:\n%q", got)
	}
	if got := ansi.Strip(messages.ToolEntry(m.msgDeps(), funcStyle, call, nil, true)); !strings.HasPrefix(got, iconBang) {
		t.Fatalf("interrupted entry missing leading bang:\n%q", got)
	}
}

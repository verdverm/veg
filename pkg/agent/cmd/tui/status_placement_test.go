package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"google.golang.org/genai"
)

// TestFormatToolMessageStatusPlacement checks that the pending spinner or
// settled check renders in the indent in front of the tool name, before the
// bar, and not inside the entry body.
func TestFormatToolMessageStatusPlacement(t *testing.T) {
	call := &genai.FunctionCall{ID: "c1", Name: "exec", Args: map[string]any{"script": "echo hi"}}
	m := testRenderModel(nil, toolVerbosityFull, thoughtVerbosityLine)

	pending := ansi.Strip(formatToolMessage(m, funcStyle, call, nil))
	if !strings.HasPrefix(pending, "  ") || !strings.Contains(string([]rune(pending)[:5]), strings.TrimSpace(m.spinner.View())) {
		t.Fatalf("pending entry missing leading spinner:\n%q", pending)
	}

	resp := &genai.FunctionResponse{ID: "c1", Name: "exec", Response: map[string]any{"status": "ok", "exitCode": float64(0), "stdout": "hi\n"}}
	settled := ansi.Strip(formatToolMessage(m, funcStyle, call, resp))
	if !strings.HasPrefix(settled, "  "+iconCheck) {
		t.Fatalf("settled entry missing leading check:\n%q", settled)
	}
	if strings.Contains(settled, " ok \n") {
		t.Fatalf("settled entry repeats the status in the body:\n%q", settled)
	}
}

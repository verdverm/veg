package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"google.golang.org/genai"
)

// TestFormatToolMessageBatchedStatusPlacement checks that a batched call's
// per-entry markers align one-to-one with the entry lines instead of piling
// up in front of the first line's name.
func TestFormatToolMessageBatchedStatusPlacement(t *testing.T) {
	args := map[string]any{"requests": []any{
		map[string]any{"script": "echo one"},
		map[string]any{"script": "echo two"},
	}}
	call := &genai.FunctionCall{ID: "c1", Name: "exec", Args: args}
	m := testRenderModel(nil, toolVerbosityFull, thoughtVerbosityLine)

	// Pending: each entry leads its own line with the pending spinner.
	pending := ansi.Strip(formatToolMessage(m, funcStyle, call, nil, false))
	lines := strings.Split(strings.TrimRight(pending, "\n"), "\n")
	if len(lines) < 2 {
		t.Fatalf("pending entry collapsed to %d line(s):\n%q", len(lines), pending)
	}
	spinnerToken := strings.TrimSpace(m.spinner.View())
	if !strings.HasPrefix(lines[0], spinnerToken+" ") {
		t.Errorf("first entry missing leading spinner: %q", lines[0])
	}
	second := strings.TrimSpace(lines[1])
	if !strings.HasPrefix(second, spinnerToken+" ") {
		t.Errorf("second entry missing leading spinner: %q", lines[1])
	}

	// Settled: each result glyph leads its own entry line.
	resp := &genai.FunctionResponse{ID: "c1", Name: "exec", Response: map[string]any{
		"results": []any{
			map[string]any{"status": "ok", "exitCode": float64(0)},
			map[string]any{"status": "ok", "exitCode": float64(1)},
		},
	}}
	settled := ansi.Strip(formatToolMessage(m, funcStyle, call, resp, false))
	settledLines := strings.Split(strings.TrimRight(settled, "\n"), "\n")
	if !strings.HasPrefix(settledLines[0], iconCheck+" ") {
		t.Errorf("first entry missing leading check: %q", settledLines[0])
	}
	var secondMarker string
	for _, line := range settledLines[1:] {
		if strings.TrimSpace(line) != "" {
			secondMarker = strings.TrimSpace(line)
			break
		}
	}
	if !strings.HasPrefix(secondMarker, iconCross) {
		t.Errorf("second entry missing leading cross: %q", secondMarker)
	}
}
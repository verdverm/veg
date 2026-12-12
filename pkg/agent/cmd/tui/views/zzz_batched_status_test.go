package views

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/messages"
	"google.golang.org/genai"
)

// TestFormatToolMessageBatchedStatusPlacement checks that a batched call's
// per-entry markers lead their own entry lines instead of piling up on the
// first line, and that the tool name rides only on the header entry.
func TestFormatToolMessageBatchedStatusPlacement(t *testing.T) {
	args := map[string]any{"requests": []any{
		map[string]any{"script": "echo one"},
		map[string]any{"script": "exit 1"},
	}}
	call := &genai.FunctionCall{ID: "c1", Name: "exec", Args: args}
	m := testRenderModel(nil, toolVerbosityFull, thoughtVerbosityLine)

	spinnerToken := strings.TrimSpace(m.spinner.View())
	lines := strings.Split(strings.TrimRight(ansi.Strip(messages.ToolEntry(m.msgDeps(), funcStyle, call, nil, false)), "\n"), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], spinnerToken+" \u2503exec") {
		t.Fatalf("pending batched entries missing leading spinners:\n%q", lines)
	}
	// The header entry leads with its marker and tool name; the second
	// request's line follows it with its own pending marker.
	seenSecond := false
	for _, line := range lines[1:] {
		if strings.Contains(line, "exit 1") && strings.HasPrefix(line, spinnerToken+" ") {
			seenSecond = true
			break
		}
	}
	if !seenSecond {
		t.Fatalf("second pending entry missing its own spinner:\n%q", lines)
	}

	resp := &genai.FunctionResponse{ID: "c1", Name: "exec", Response: map[string]any{
		"results": []any{
			map[string]any{"status": "ok", "exitCode": float64(0), "stdout": "one\n"},
			map[string]any{"status": "error", "exitCode": float64(1)},
		},
	}}
	settled := strings.Split(strings.TrimRight(ansi.Strip(messages.ToolEntry(m.msgDeps(), funcStyle, call, resp, false)), "\n"), "\n")
	if !strings.HasPrefix(settled[0], iconCheck+" \u2503exec") {
		t.Errorf("header entry missing leading check and tool name: %q", settled[0])
	}
	// Each entry is a block; its first line leads with its own marker.
	for _, line := range settled[1:] {
		if strings.Contains(line, "exit 1") {
			if !strings.HasPrefix(line, iconCross+" ") {
				t.Errorf("second entry missing leading cross: %q", line)
			}
		}
	}
}

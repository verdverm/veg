package messages

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"google.golang.org/genai"
)

// testDeps is a deterministic Deps for component tests: a fixed spinner
// glyph, idle processing, and the given verbosity.
func testDeps(tool ToolVerbosity, thought ThoughtVerbosity) Deps {
	return Deps{
		Spinner:          func() string { return "…" },
		Processing:       func() bool { return false },
		Since:            func(time.Time) time.Duration { return 0 },
		Styles:           DefaultStyles(true),
		ToolVerbosity:    tool,
		ThoughtVerbosity: thought,
	}
}

// plain strips ANSI and the trailing newline from a part's view.
func plain(s string) string {
	return strings.TrimRight(ansi.Strip(s), "\n")
}

func TestExecCallAndResponse(t *testing.T) {
	deps := testDeps(ToolVerbosityFull, ThoughtVerbosityLine)
	p := NewTool(deps, deps.Styles,
		&genai.FunctionCall{ID: "c1", Name: "exec", Args: map[string]any{"script": "printf hello"}},
		&genai.FunctionResponse{ID: "c1", Name: "exec", Response: map[string]any{
			"status": "ok", "exitCode": float64(0), "stdout": "hello\n", "stderr": "",
		}})
	got := plain(p.View())
	// The status rides in the marker slot; the body leads with the exit code.
	for _, want := range []string{"printf hello", "0", "--- stdout ---", "hello", "--- stderr ---"} {
		if !strings.Contains(got, want) {
			t.Errorf("exec view missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "%!") {
		t.Errorf("exec view contains a fmt diagnostic: %q", got)
	}
	if strings.Contains(got, " ok ") {
		t.Errorf("exec view repeats the status in the body: %q", got)
	}
}

func TestFsReadCallAndResponse(t *testing.T) {
	deps := testDeps(ToolVerbosityFull, ThoughtVerbosityLine)
	call := NewTool(deps, deps.Styles,
		&genai.FunctionCall{Name: "fs_read", Args: map[string]any{"path": "README.md", "startLine": float64(10), "endLine": float64(20)}}, nil)
	if got := plain(call.View()); !strings.HasPrefix(got, "… ┃fs_read: README.md:10-20") {
		t.Fatalf("fs_read call = %q", got)
	}

	full := NewTool(deps, deps.Styles,
		&genai.FunctionCall{Name: "fs_read", Args: map[string]any{"path": "README.md"}},
		&genai.FunctionResponse{Name: "fs_read", Response: map[string]any{
			"path": "README.md", "status": "ok", "content": "# veg\n",
		}})
	if got := plain(full.View()); !strings.Contains(got, "README.md:full") || !strings.Contains(got, "# veg") {
		t.Fatalf("fs_read response = %q", got)
	}
}

func TestUnknownToolFallsBackToJSON(t *testing.T) {
	deps := testDeps(ToolVerbosityFull, ThoughtVerbosityLine)
	p := NewTool(deps, deps.Styles,
		&genai.FunctionCall{Name: "mystery", Args: map[string]any{"x": 1}},
		&genai.FunctionResponse{Name: "mystery", Response: map[string]any{"ok": true}})
	got := plain(p.View())
	if !strings.Contains(got, "┃mystery") || !strings.Contains(got, `{"ok":true}`) {
		t.Fatalf("fallback view = %q", got)
	}
}

// TestBatchedEntriesCarryOwnMarkers checks that a batched call's per-entry
// markers lead their own entry lines instead of piling up on the first.
func TestBatchedEntriesCarryOwnMarkers(t *testing.T) {
	deps := testDeps(ToolVerbosityFull, ThoughtVerbosityLine)
	call := &genai.FunctionCall{ID: "c1", Name: "exec", Args: map[string]any{"requests": []any{
		map[string]any{"script": "echo one"},
		map[string]any{"script": "exit 1"},
	}}}

	pending := NewTool(deps, deps.Styles, call, nil)
	lines := strings.Split(plain(pending.View()), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "… ┃exec") {
		t.Fatalf("pending batched entries missing leading spinners:\n%q", lines)
	}
	seenSecond := false
	for _, line := range lines[1:] {
		if strings.Contains(line, "exit 1") && strings.HasPrefix(line, "… ") {
			seenSecond = true
			break
		}
	}
	if !seenSecond {
		t.Fatalf("second pending entry missing its own marker:\n%q", lines)
	}

	resp := &genai.FunctionResponse{ID: "c1", Name: "exec", Response: map[string]any{
		"results": []any{
			map[string]any{"status": "ok", "exitCode": float64(0), "stdout": "one\n"},
			map[string]any{"status": "error", "exitCode": float64(1)},
		},
	}}
	settled := NewTool(deps, deps.Styles, call, resp)
	lines = strings.Split(plain(settled.View()), "\n")
	if !strings.HasPrefix(lines[0], IconCheck+" ┃exec") {
		t.Errorf("header entry missing leading check and tool name: %q", lines[0])
	}
	for _, line := range lines[1:] {
		if strings.Contains(line, "exit 1") && !strings.HasPrefix(line, IconCross+" ") {
			t.Errorf("failed entry missing leading cross: %q", line)
		}
	}
}

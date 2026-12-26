package cmd

import (
	"strings"
	"testing"
	"text/template"
)

func TestSessionExportRender(t *testing.T) {
	tmpl := template.Must(template.New("session-export").Parse(sessionExportTemplate))
	data := sessionExportData{
		ID:         "sid-1",
		AppName:    "veg",
		UserID:     "default",
		LastUpdate: "2026-01-01 10:00:00 UTC",
		Entries: []sessionExportEntry{{
			Author:         "model",
			Time:           "2026-01-01 10:00:01 UTC",
			ThoughtLengths: []int{42},
			ToolCalls: []sessionExportToolCall{
				{Name: "fs_read", Args: formatExportArgs(map[string]any{"path": "main.go"})},
				{Name: "fs_write", Args: formatExportArgs(map[string]any{"path": "a.txt", "content": "secret body"})},
			},
		}},
	}

	var sb strings.Builder
	if err := tmpl.Execute(&sb, data); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	for _, want := range []string{
		"# Session sid-1",
		"[thinking: 42 chars]",
		`{"path":"main.go"}`,
		`"content":"<11 chars>"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
	if strings.Contains(out, "secret body") {
		t.Errorf("output leaked write content:\n%s", out)
	}
}

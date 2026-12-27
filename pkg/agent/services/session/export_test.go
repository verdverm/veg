package session

import (
	"encoding/json"
	"strings"
	"testing"
	"text/template"
)

func TestExportTemplate(t *testing.T) {
	tmpl := template.Must(template.New("session-export").Funcs(template.FuncMap{
		"json": func(v any) string { b, _ := json.MarshalIndent(v, "", "  "); return string(b) },
	}).Parse(exportTemplate))
	data := exportData{
		ID:         "sid-1",
		AppName:    "veg",
		UserID:     "default",
		LastUpdate: "2026-01-01 10:00:00 UTC",
		Agent:      "coding",
		Model:      "test-model",
		InitEnv:    map[string]any{"name": "env-1"},
		Entries: []exportEntry{{
			Author:   "user",
			Time:     "2026-01-01 10:00:00 UTC",
			ShowInit: true,
			Texts:    []string{"start prompt"},
		}, {
			Author:         "model",
			Time:           "2026-01-01 10:00:01 UTC",
			ThoughtLengths: []int{42},
			ToolCalls: []exportToolCall{
				{Name: "fs_read", Args: map[string]any{"path": "main.go"}},
				{Name: "fs_write", Args: map[string]any{"path": "a.txt"}},
				{Name: "exec", Args: map[string]any{"script": "go test ./..."}},
			},
			ToolResults: []exportToolResult{
				{Name: "fs_read", Data: map[string]any{"content": "file text body"}},
				{Name: "exec", Data: map[string]any{"stdout": "ok output"}},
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
		"### Initial Environment",
		`"name": "env-1"`,
		"[thinking: 42 chars]",
		"### fs_read",
		"- path: `main.go`",
		"### fs_write",
		"### exec",
		"go test ./...",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
	if strings.Contains(out, "file text body") {
		t.Errorf("expected fs_read result not to be rendered:\n%s", out)
	}
	if !strings.Contains(out, "ok output") {
		t.Errorf("expected exec result to be rendered:\n%s", out)
	}
	if strings.Index(out, "### Initial Environment") > strings.Index(out, "start prompt") {
		t.Errorf("initEnv should appear before first user message:\n%s", out)
	}
}

package session

import (
	"strings"
	"testing"
)

func TestExportTemplate(t *testing.T) {
	tmpl, err := parseExportTemplate()
	if err != nil {
		t.Fatal(err)
	}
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
				{Name: "fs_read", Pairs: []ToolPair{{Request: map[string]any{"path": "main.go"}, Result: map[string]any{"content": "file text body"}}}},
				{Name: "fs_write", Pairs: []ToolPair{{Request: map[string]any{"path": "a.go", "content": "package a"}, Result: map[string]any{"status": "ok"}}}},
				{Name: "exec", Pairs: []ToolPair{{Request: map[string]any{"script": "go test ./..."}, Result: map[string]any{"stdout": "ok output", "exitCode": 0}}}},
			},
		}},
	}

	outBytes, err := tmpl.Render(data)
	if err != nil {
		t.Fatal(err)
	}
	out := string(outBytes)
	for _, want := range []string{
		"# Session sid-1",
		"### Initial Environment",
		`"name": "env-1"`,
		"[thinking: 42 chars]",
		"### fs_read",
		"- path: `main.go`",
		"```go",
		"package a",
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

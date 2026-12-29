package session

import (
	"strings"
	"testing"
)

func TestExportTemplate(t *testing.T) {
	for _, format := range []string{"default", "minimal", "verbose"} {
		tmpl, err := parseExportTemplate(format)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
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
				Items:    []exportItem{{Text: "start prompt"}},
			}, {
				Author: "model",
				Time:   "2026-01-01 10:00:01 UTC",
				Items: []exportItem{
					{Tool: &exportToolCall{Name: "exec", Pairs: []ToolPair{{Request: map[string]any{"script": "go test ./..."}, Result: map[string]any{"stdout": "ok output", "exitCode": 0}}}}},
					{ThoughtLength: 42},
					{Text: "after tool"},
					{Tool: &exportToolCall{Name: "fs_read", Pairs: []ToolPair{{Request: map[string]any{"path": "main.go"}, Result: map[string]any{"content": "file text body"}}}}},
					{Tool: &exportToolCall{Name: "fs_write", Pairs: []ToolPair{{Request: map[string]any{"path": "a.go", "content": "package a"}, Result: map[string]any{"status": "ok"}}}}},
				},
			}},
		}

		outBytes, err := tmpl.Render(data)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		out := string(outBytes)
		if !strings.Contains(out, "# Session sid-1") {
			t.Errorf("%s: expected header, got:\n%s", format, out)
		}
		if format == "minimal" {
			if strings.Contains(out, "go test ./...") || !strings.Contains(out, "start prompt") {
				t.Errorf("minimal should render only text:\n%s", out)
			}
			continue
		}
		for _, want := range []string{"[thinking: 42 chars]", "### fs_read", "### exec"} {
			if !strings.Contains(out, want) {
				t.Errorf("expected output to contain %q, got:\n%s", want, out)
			}
		}
		if strings.Index(out, "### exec") > strings.Index(out, "[thinking: 42 chars]") || strings.Index(out, "[thinking: 42 chars]") > strings.Index(out, "after tool") || strings.Index(out, "after tool") > strings.Index(out, "### fs_read") {
			t.Errorf("%s: item order not preserved:\n%s", format, out)
		}
		if format == "default" {
			for _, want := range []string{"### Initial Environment", "- path: `main.go`", "package a", "go test ./..."} {
				if !strings.Contains(out, want) {
					t.Errorf("expected default output to contain %q", want)
				}
			}
			if strings.Contains(out, "file text body") {
				t.Errorf("unexpected default output:\n%s", out)
			}
		}
	}
	if _, err := parseExportTemplate("bogus"); err == nil {
		t.Fatal("expected error for missing template format")
	}
}

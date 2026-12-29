package config_test

import (
	"os"
	"path/filepath"
	"testing"

	agentconfig "github.com/verdverm/veg/pkg/agent/config"
)

func TestPrepareTemplatesMissingEmbedDir(t *testing.T) {
	cfg := agentconfig.NewConfig()
	if err := agentconfig.PrepareTemplates(cfg, t.TempDir()); err != nil {
		t.Fatalf("PrepareTemplates with missing .veg/embed returned error: %v", err)
	}
	if len(cfg.Templates) != 0 {
		t.Fatalf("expected no templates, got %v", cfg.Templates)
	}
}

func TestPrepareTemplatesLoadsAndCrossRegisters(t *testing.T) {
	cwd := t.TempDir()
	dir := filepath.Join(cwd, cfgEmbedDir(t))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hello.md"), []byte("hi {{.Name}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := agentconfig.NewConfig()
	if err := agentconfig.PrepareTemplates(cfg, cwd); err != nil {
		t.Fatalf("PrepareTemplates: %v", err)
	}
	if len(cfg.Templates) != 1 {
		t.Fatalf("expected 1 template, got %d", len(cfg.Templates))
	}
}

func cfgEmbedDir(t *testing.T) string {
	t.Helper()
	return agentconfig.NewConfig().EmbedDir
}

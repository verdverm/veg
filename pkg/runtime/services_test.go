package runtime

import (
	"path/filepath"
	"testing"

	"github.com/verdverm/veg/pkg/config"
)

func TestInitServicesIdempotentAndClose(t *testing.T) {
	oldConn, oldDir := config.Veg.DatabaseConn, config.Veg.UserDataDir
	t.Cleanup(func() {
		config.Veg.DatabaseConn, config.Veg.UserDataDir = oldConn, oldDir
	})
	dir := t.TempDir()
	config.Veg.DatabaseConn = filepath.Join(dir, "veg.db")
	config.Veg.UserDataDir = dir

	r := &Runtime{}
	if err := r.InitServices(); err != nil {
		t.Fatalf("first InitServices: %v", err)
	}
	first := r.DB
	if first == nil {
		t.Fatal("expected non-nil DB")
	}
	if err := r.InitServices(); err != nil {
		t.Fatalf("second InitServices: %v", err)
	}
	if r.DB != first {
		t.Fatal("second InitServices replaced R.DB")
	}
	sqlDB, err := first.DB()
	if err != nil {
		t.Fatalf("sql.DB: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := sqlDB.Ping(); err == nil {
		t.Fatal("expected closed sql.DB after Close")
	}
	if err := r.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestAgentAccessorNilWithoutNeeds(t *testing.T) {
	r := &Runtime{}
	if r.Agent() != nil {
		t.Fatal("expected nil Agent() when Needs.Agent is false")
	}
}

func TestInitAgentWithoutCUE(t *testing.T) {
	oldConn, oldDir := config.Veg.DatabaseConn, config.Veg.UserDataDir
	t.Cleanup(func() {
		config.Veg.DatabaseConn, config.Veg.UserDataDir = oldConn, oldDir
	})
	dir := t.TempDir()
	config.Veg.DatabaseConn = filepath.Join(dir, "veg.db")
	config.Veg.UserDataDir = dir

	r := &Runtime{}
	if err := r.InitServices(); err != nil {
		t.Fatalf("InitServices: %v", err)
	}
	defer r.Close()
	if err := r.InitAgent(); err != nil {
		t.Fatalf("InitAgent: %v", err)
	}
	if r.Agent() == nil || r.Agent() != r.Agent() {
		t.Fatal("expected non-nil, identical AR across repeated Agent() calls")
	}
	if r.AgentConfig() == nil {
		t.Fatal("expected non-nil AgentConfig()")
	}
}

func TestInitAgentNeedsDefersConstructionUntilEnriched(t *testing.T) {
	oldConn, oldDir := config.Veg.DatabaseConn, config.Veg.UserDataDir
	t.Cleanup(func() {
		config.Veg.DatabaseConn, config.Veg.UserDataDir = oldConn, oldDir
	})
	dir := t.TempDir()
	config.Veg.DatabaseConn = filepath.Join(dir, "veg.db")
	config.Veg.UserDataDir = dir

	r := &Runtime{}
	defer r.Close()
	if err := r.Init(Needs{Agent: true}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if r.DB == nil {
		t.Fatal("expected Needs.Agent to imply Database")
	}
	if r.Agent() != nil {
		t.Fatal("expected Init not to build AR before Load/Enrich")
	}
	if err := r.Enrich(); err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if err := r.InitAgent(); err != nil {
		t.Fatalf("InitAgent: %v", err)
	}
	if r.Agent() == nil || r.Agent().GetAgenticConfig() != r.AgentConfig() {
		t.Fatal("expected AR built from enriched AgentConfig")
	}
}

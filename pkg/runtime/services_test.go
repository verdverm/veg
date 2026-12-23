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

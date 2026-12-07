// Package goldentest is a dependency-free golden-file helper for TUI tests.
// It exists instead of charmbracelet/x/exp/golden so no new module dependency
// is introduced for this phase. Behavior matches: content is escaped, compared,
// and rewritten with `go test -update`.
package goldentest

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

var update = flag.Bool("update", false, "update golden files")

// Normalize strips styling and makes line endings and trailing whitespace
// deterministic, which is what makes content goldens stable across terminals.
func Normalize(s string) string {
	s = ansi.Strip(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")

	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// RequireEqual compares got against testdata/<name>.golden after Normalize.
// Run with -update to write the file.
func RequireEqual(tb testing.TB, name string, got string) {
	tb.Helper()

	got = Normalize(got)
	path := filepath.Join("testdata", name+".golden")

	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			tb.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got+"\n"), 0o600); err != nil {
			tb.Fatal(err)
		}
	}

	want, err := os.ReadFile(path)
	if err != nil {
		tb.Fatalf("reading golden %s: %v (run with -update to create it)", path, err)
	}

	if got+"\n" != string(want) {
		tb.Errorf("golden mismatch %s\n--- want ---\n%s\n--- got ---\n%s", path, want, got)
	}
}

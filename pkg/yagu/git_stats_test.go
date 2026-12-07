package yagu

import (
	"errors"
	"strings"
	"testing"
)

func z(args ...string) string {
	out := ""
	for _, a := range args {
		out += a + "\x00"
	}
	return out
}

func TestParseGitNameStatusZ(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []GitNameStatus
	}{
		{"empty", "", nil},
		{"single modified", z("M", "a.go"),
			[]GitNameStatus{{Status: "M", Path: "a.go"}}},
		{"added and deleted", z("A", "new.go", "D", "gone.go"),
			[]GitNameStatus{
				{Status: "A", Path: "new.go"},
				{Status: "D", Path: "gone.go"},
			}},
		{"rename carries both paths", z("R100", "old.go", "new.go"),
			[]GitNameStatus{{Status: "R", Path: "new.go", FromPath: "old.go"}}},
		{"copy keeps destination", z("C75", "src.go", "dst.go"),
			[]GitNameStatus{{Status: "C", Path: "dst.go", FromPath: "src.go"}}},
		{"paths with newline and tab", z("M", "weird\tname\n.go"),
			[]GitNameStatus{{Status: "M", Path: "weird\tname\n.go"}}},
		{"unmerged", z("U", "conflict.go"),
			[]GitNameStatus{{Status: "U", Path: "conflict.go"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseGitNameStatusZ(tt.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d entries, want %d: %+v", len(got), len(tt.want), got)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("entry %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestParseGitNameStatusZTruncated(t *testing.T) {
	if _, err := ParseGitNameStatusZ("M\x00"); err == nil {
		t.Fatal("expected error for status with no path")
	}
	if _, err := ParseGitNameStatusZ(z("R100", "only.go")); err == nil {
		// R with a single path is a status plus destination but no source.
		t.Fatal("expected error for rename missing source path")
	}
}

func TestParseGitNumstatZ(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []GitNumstat
	}{
		{"empty", "", nil},
		{"counts", z("10\t2\ta.go", "0\t7\tb.go"),
			[]GitNumstat{
				{Added: 10, Deleted: 2, Path: "a.go"},
				{Added: 0, Deleted: 7, Path: "b.go"},
			}},
		{"binary reports dash", z("-\t-\timg.png"),
			[]GitNumstat{{Path: "img.png", Binary: true}}},
		{"path containing tabs", z("1\t2\tweird	path.go"),
			[]GitNumstat{{Added: 1, Deleted: 2, Path: "weird	path.go"}}},
		// Renames/copies emit the counts record with an empty path, then the
		// source and destination paths as separate NUL fields. Reproduced from
		// `git diff --numstat -z` on a staged rename of a committed file.
		{"rename", z("0\t0\t", "old.md", "docs/new.md"),
			[]GitNumstat{{Added: 0, Deleted: 0, Path: "docs/new.md"}}},
		{"rename after normal entries", z("10\t2\ta.go", "3\t0\t", "src/old.go", "src/renamed.go"),
			[]GitNumstat{
				{Added: 10, Deleted: 2, Path: "a.go"},
				{Added: 3, Deleted: 0, Path: "src/renamed.go"},
			}},
		{"binary rename", z("-\t-\t", "a.png", "b.png"),
			[]GitNumstat{{Path: "b.png", Binary: true}}},
	}

	// Truncated rename: counts record with empty path but no path fields
	// after it.
	if _, err := ParseGitNumstatZ(z("1\t2\t")); err == nil {
		t.Error("expected error for rename record missing path fields")
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseGitNumstatZ(tt.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d records, want %d: %+v", len(got), len(tt.want), got)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("record %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestParseGitNumstatZMalformed(t *testing.T) {
	for _, in := range []string{
		"no tabs\x00",
		"1\t2\x00",
		z("x\t2\tbad.go"),
		z("1\tx\tbad.go"),
	} {
		if _, err := ParseGitNumstatZ(in); err == nil {
			t.Errorf("ParseGitNumstatZ(%q) expected error", in)
		}
	}
}

func TestGitChangeStats(t *testing.T) {
	nameStatus := z("A", "new.go", "M", "mod.go", "D", "gone.go", "R100", "old.go", "moved.go")
	numstat := z("10\t2\tnew.go", "5\t1\tmod.go", "0\t7\tgone.go", "-\t-\tmoved.go")

	got, err := GitChangeStats(nameStatus, numstat)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := GitFileStats{AddFiles: 1, ModFiles: 2, DelFiles: 1, AddLines: 15, DelLines: 10}
	if got != want {
		t.Fatalf("GitChangeStats() = %+v, want %+v", got, want)
	}
}

func TestGitChangeStatsClean(t *testing.T) {
	got, err := GitChangeStats("", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != (GitFileStats{}) {
		t.Fatalf("GitChangeStats() = %+v, want zero", got)
	}
}

func TestGitBranchName(t *testing.T) {
	tests := []struct {
		name     string
		stdout   string
		stderr   string
		exitCode int
		want     string
		wantErr  bool
	}{
		{"branch", "main\n", "", 0, "main", false},
		{"detached head is not an error", "", "error: ref HEAD is not a symbolic ref", 1, "", false},
		{"not a repo", "", "fatal: not a git repository", 128, "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := GitBranchName(tt.stdout, tt.stderr, tt.exitCode)
			if got != tt.want {
				t.Errorf("branch = %q, want %q", got, tt.want)
			}
			if tt.wantErr {
				if !errors.Is(err, ErrNotGitRepo) {
					t.Fatalf("err = %v, want ErrNotGitRepo", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestIsNotGitRepo(t *testing.T) {
	if !IsNotGitRepo("fatal: not a git repository (or any of the parent directories): .git") {
		t.Error("expected not-a-repo detection")
	}
	if IsNotGitRepo("fatal: Unable to read current working directory: No such file or directory") {
		t.Error("unrelated failure misclassified as not-a-repo")
	}
}

func TestGitErr(t *testing.T) {
	repoErr := gitErr(128, "fatal: not a git repository")
	if !errors.Is(repoErr, ErrNotGitRepo) {
		t.Fatalf("err = %v, want wrapped ErrNotGitRepo", repoErr)
	}

	other := gitErr(128, "fatal: bad revision 'HEAD'")
	if other == nil || errors.Is(other, ErrNotGitRepo) {
		t.Fatalf("err = %v, want plain failure not tagged ErrNotGitRepo", other)
	}
	if !strings.Contains(other.Error(), "128") || !strings.Contains(other.Error(), "bad revision") {
		t.Fatalf("err = %v, want exit code and stderr in message", other)
	}

	bare := gitErr(2, "")
	if bare == nil || !strings.Contains(bare.Error(), "2") {
		t.Fatalf("err = %v, want exit code in message", bare)
	}
}

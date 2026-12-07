package yagu

import (
	"fmt"
	"io/ioutil"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport/http"
)

func FindGitRepoAbsPath(dir string) (string, error) {
	var err error
	if dir == "" {
		dir, err = os.Getwd()
		if err != nil {
			return "", err
		}
	}

	dir, err = filepath.Abs(dir)
	if err != nil {
		return "", err
	}

	found := false

	for !found && dir != "/" {
		try := filepath.Join(dir, ".git")
		info, err := os.Stat(try)
		if err == nil && info.IsDir() {
			found = true
			break
		}

		next := filepath.Clean(filepath.Join(dir, ".."))
		dir = next
	}

	if !found {
		return "", nil
	}

	return dir, nil
}

// FindRemoteRepoRootAndClone walks a path back until
// it finds a valid git repo, cloning it into a tmp dir
func FindRemoteRepoRootAndClone(repo, ver string) (root, dir string, err error) {
	parts := strings.Split(repo, "/")
	for i := len(parts); i > 1; i-- {
		r := strings.Join(parts[:i], "/")
		fmt.Println("trying...", r)
		dir, err = CloneRepoIntoTmp("https://" + r, ver)
		if err == nil {
			return r, dir, nil
		}
		err = os.RemoveAll(dir)
		if err != nil {
			return r, dir, err
		}
	}

	return "", "", fmt.Errorf("failed to find remote git repo from %s@%s", repo, ver)
}

func CloneRepoIntoTmp(srcUrl, srcVer string) (string, error) {

	co, err := SetupGitOptions(srcUrl, srcVer)
	if err != nil {
		return "", err
	}

	// temp dir to clone to
	dir, err := ioutil.TempDir("", "")
	if err != nil {
		return "", err
	}

	// Clones the repository into the worktree (fs) and storer all the .git
	// content into the storer
	_, err = git.PlainClone(dir, false, co)
	if err != nil {
		return dir, err
	}

	return dir, nil
}

func CloneRepoIntoDir(srcUrl, srcVer, dest string) error {

	co, err := SetupGitOptions(srcUrl, srcVer)
	if err != nil {
		return err
	}

	// Clones the repository into the worktree (fs) and storer all the .git
	// content into the storer
	_, err = git.PlainClone(dest, false, co)
	if err != nil {
		return err
	}

	return nil
}

func SetupGitOptions(srcUrl, srcVer string) (*git.CloneOptions, error) {
	co := &git.CloneOptions{
		URL: srcUrl,
		// Progress: os.Stdout,
		// SingleBranch: true,
	}

	if srcVer != "" {
		co.ReferenceName = plumbing.ReferenceName(srcVer)
	}

	err := SetupGitAuth(srcUrl, srcVer, co)
	if err != nil {
		return co, err
	}

	return co, nil
}

func SetupGitAuth(srcUrl, srcVer string, co *git.CloneOptions) error {

	// GitHub variations
	if strings.Contains(srcUrl, "github.com") {
		if os.Getenv("GITHUB_TOKEN") != "" {
			co.Auth = &http.BasicAuth{
				Username: "github-token", // yes, this can be anything except an empty string
				Password: os.Getenv("GITHUB_TOKEN"),
			}
			return nil
		}
	}

	// GitLab variations
	if strings.Contains(srcUrl, "gitlab.com") {
		if os.Getenv("GITLAB_TOKEN") != "" {
			co.Auth = &http.TokenAuth{
				Token: os.Getenv("GITLAB_TOKEN"),
			}
			return nil
		}
		if os.Getenv("GITLAB_USERNAME") != "" && os.Getenv("GITLAB_PASSWORD") != "" {
			co.Auth = &http.BasicAuth{
				Username: os.Getenv("GITLAB_USERNAME"),
				Password: os.Getenv("GITLAB_PASSWORD"),
			}
			return nil
		}
	}

	// BitBucket variations
	if strings.Contains(srcUrl, "bitbucket.org") {
		if os.Getenv("BITBUCKET_TOKEN") != "" {
			co.Auth = &http.TokenAuth{
				Token: os.Getenv("BITBUCKET_TOKEN"),
			}
			return nil
		}
		if os.Getenv("BITBUCKET_USERNAME") != "" && os.Getenv("BITBUCKET_PASSWORD") != "" {
			co.Auth = &http.BasicAuth{
				Username: os.Getenv("BITBUCKET_USERNAME"),
				Password: os.Getenv("BITBUCKET_PASSWORD"),
			}
			return nil
		}
	}

	return nil
}

/*
# git info setup
GIT_ROOT   :=$(shell git rev-parse --show-toplevel)
GIT_COMMIT :=$(shell git log -1 --pretty=format:"%h")
GIT_BRANCH :=$(shell git rev-parse --abbrev-ref HEAD | tr -d "\n")
GIT_TAG    :=$(shell git tag --points-at HEAD | tr -d "\n")
GIT_DIFF   :=$(shell git diff)
GIT_DIRTY  :=$(if $(GIT_DIFF),-dirty,)

# image tag setup
IMAGE_TAG :=$(GIT_COMMIT)
IMAGE_TAG :=$(if $(GIT_TAG),$(GIT_TAG),$(IMAGE_TAG))
IMAGE_TAG :=$(IMAGE_TAG)$(GIT_DIRTY)
*/

// InRepo returns true if the current working directory is within a git repo.
func InGitRepo() bool {
	return exec.Command("git", "rev-parse", "--git-dir").Run() == nil
}

// RepoRoot returns the root path of the git repo, or an error if the current
// working directory is not within a git repo.
func GitRepoRoot() (string, error) {
	b, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	return strings.Trim(string(b), "\n"), err
}

func GitCommit() (string, error) {
	b, err := exec.Command("git", "rev-parse", "HEAD").Output()
	return strings.Trim(string(b), "\n"), err
}

func GitShortSHA() (string, error) {
	b, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	return strings.Trim(string(b), "\n"), err
}

func GitBranch() (string, error) {
	b, err := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD").Output()
	return strings.Trim(string(b), "\n"), err
}

func GitTag() (string, error) {
	b, err := exec.Command("git", "tag", "--points-at=HEAD").Output()
	return strings.Trim(string(b), "\n"), err
}

func GitTagsAtCommit(commit string) ([]string, error) {
	b, err := exec.Command("git", "tag", "--points-at="+commit).Output()
	return strings.Fields(strings.Trim(string(b), "\n")), err
}

func GitDiff() (string, error) {
	b, err := exec.Command("git", "diff").Output()
	return strings.Trim(string(b), "\n"), err
}

func GitDirty() (bool, string, error) {
	diff, err := GitDiff()
	if err != nil {
		return true, diff, err
	}
	return strings.TrimSpace(diff) != "", diff, nil
}

// Attempts to return the current git branch
func CurrentGitBranch() (string, error) {
	b, err := exec.Command("git", "branch").Output()
	if err != nil {
		return "", err
	}
	branches := strings.Split(string(b), "\n")
	for _, branch := range branches {
		if strings.HasPrefix(branch, "* ") {
			return strings.TrimPrefix(branch, "* "), nil
		}
	}
	return "", fmt.Errorf("no current branch found")
}

// ---------------------------------------------------------------------------
// Git output parsers
//
// These parse git output captured elsewhere (a container, a remote host, ...)
// rather than run here, so every entry point takes raw stdout/stderr and an
// exit code. Prefer the -z (NUL-separated) git flags: they are the only
// machine formats that neither quote nor fold paths, so no path can break the
// parse. Every parser is pure and safe to table-test.
// ---------------------------------------------------------------------------

// ErrNotGitRepo reports output from a directory that is not a git repository.
var ErrNotGitRepo = fmt.Errorf("not a git repository")

// IsNotGitRepo reports whether git stderr indicates the command was run
// outside a repository, as opposed to a real failure.
func IsNotGitRepo(stderr string) bool {
	s := strings.ToLower(stderr)
	return strings.Contains(s, "not a git repository") ||
		strings.Contains(s, "does not have a commit")
}

// gitErr wraps a nonzero exit with its stderr for diagnostics.
func gitErr(exitCode int, stderr string) error {
	if IsNotGitRepo(stderr) {
		return fmt.Errorf("%w: %s", ErrNotGitRepo, strings.TrimSpace(stderr))
	}
	return GitExitError(exitCode, stderr)
}

// GitExitError builds the error for a nonzero git exit from its code and
// stderr, for callers that run git themselves.
func GitExitError(exitCode int, stderr string) error {
	if exitCode == 0 {
		return nil
	}
	msg := strings.TrimSpace(stderr)
	if msg == "" {
		return fmt.Errorf("git exited with code %d", exitCode)
	}
	return fmt.Errorf("git exited with code %d: %s", exitCode, msg)
}

// GitBranchName parses the branch from `git symbolic-ref --short -q HEAD`
// output, which prints only the short branch name. A detached HEAD prints
// nothing (the command exits nonzero), in which case GitShortSHA output is the
// usable name.
func GitBranchName(stdout, stderr string, exitCode int) (string, error) {
	if exitCode != 0 {
		if IsNotGitRepo(stderr) {
			return "", gitErr(exitCode, stderr)
		}
		// Detached HEAD: symbolic-ref found no branch, not an error.
		return "", nil
	}
	return strings.TrimSpace(stdout), nil
}

// GitNameStatus is one entry of `git diff --name-status -z` (or the equivalent
// status/ls-files output). Renames and copies carry both paths; Path is the
// destination, FromPath the source.
type GitNameStatus struct {
	Status   string // A, M, D, R, C, T, U, ?
	Path     string
	FromPath string
}

// ParseGitNameStatusZ parses NUL-separated `--name-status` output: a status
// field, a path, and for rename/copy statuses a third source path.
// Status scores (R100, C75) are reduced to their letter.
func ParseGitNameStatusZ(stdout string) ([]GitNameStatus, error) {
	fields := splitZ(stdout)
	out := make([]GitNameStatus, 0, len(fields))
	for i := 0; i < len(fields); {
		status := fields[i]
		if status == "" {
			i++
			continue
		}
		letter := status[0:1]
		if i+1 >= len(fields) {
			return nil, fmt.Errorf("git name-status: status %q missing path", status)
		}
		entry := GitNameStatus{Status: letter, Path: fields[i+1]}
		i += 2
		// Rename and copy report the source path as an extra field.
		switch letter {
		case "R", "C":
			if i >= len(fields) {
				return nil, fmt.Errorf("git name-status: %s missing source path", status)
			}
			entry.FromPath = entry.Path
			entry.Path = fields[i]
			i++
		}
		out = append(out, entry)
	}
	return out, nil
}

// GitNumstat is one entry of `git diff --numstat -z`: line counts for a
// single path. Binary files report "-" for both counts, which git means as
// "changed, uncountable", so Binary is set and the counts stay zero.
type GitNumstat struct {
	Added   int
	Deleted int
	Path    string
	Binary  bool
}

// ParseGitNumstatZ parses NUL-separated `--numstat` output. Each record is
// "added\tdeleted\tpath"; paths are raw, so they may contain tabs or newlines.
//
// Rename and copy entries emit two path fields in -z mode: the record after
// the counts is empty, followed by the source path and the destination path
// as separate NUL fields (e.g. `git mv a.md b.md` yields the records
// "0\t0\t", "a.md", "b.md"). The empty record carries no counts of its own;
// the counts belong to the rename pair and are reported once, on the merged
// entry (binary renames report "-" and set Binary).
func ParseGitNumstatZ(stdout string) ([]GitNumstat, error) {
	records := splitZ(stdout)
	out := make([]GitNumstat, 0, len(records))
	for i := 0; i < len(records); i++ {
		rec := records[i]
		if rec == "" {
			continue
		}
		// Count fields are tab-separated; the path is everything after the
		// second tab and is not escaped.
		rest := rec
		addedStr, rest2, ok := strings.Cut(rest, "\t")
		if !ok {
			return nil, fmt.Errorf("git numstat: malformed record %q", rec)
		}
		rest = rest2
		deletedStr, path, ok := strings.Cut(rest, "\t")
		if !ok {
			return nil, fmt.Errorf("git numstat: malformed record %q", rec)
		}

		n := GitNumstat{Path: path}
		if path == "" {
			// Rename/copy: the source and destination paths arrive as their
			// own NUL fields after the counts record.
			if i+2 >= len(records) {
				return nil, fmt.Errorf("git numstat: rename record missing paths after %q", rec)
			}
			n.Path = records[i+2]
			i += 2
		}
		if addedStr == "-" || deletedStr == "-" {
			n.Binary = true
			out = append(out, n)
			continue
		}
		var err error
		if n.Added, err = strconv.Atoi(addedStr); err != nil {
			return nil, fmt.Errorf("git numstat: bad added count %q: %w", addedStr, err)
		}
		if n.Deleted, err = strconv.Atoi(deletedStr); err != nil {
			return nil, fmt.Errorf("git numstat: bad deleted count %q: %w", deletedStr, err)
		}
		out = append(out, n)
	}
	return out, nil
}

// GitFileStats is a summary of changed files and lines, the shape used by
// status lines and turn summaries.
type GitFileStats struct {
	AddFiles int
	ModFiles int
	DelFiles int
	AddLines int
	DelLines int
}

// GitChangeStats folds --name-status and --numstat output into counts.
// Statuses that are neither clearly added nor deleted (modify, rename, copy,
// typechange) count as modified.
func GitChangeStats(nameStatusStdout, numstatStdout string) (GitFileStats, error) {
	var stats GitFileStats

	entries, err := ParseGitNameStatusZ(nameStatusStdout)
	if err != nil {
		return stats, err
	}
	for _, e := range entries {
		switch e.Status {
		case "A":
			stats.AddFiles++
		case "D":
			stats.DelFiles++
		default:
			stats.ModFiles++
		}
	}

	lines, err := ParseGitNumstatZ(numstatStdout)
	if err != nil {
		return stats, err
	}
	for _, l := range lines {
		stats.AddLines += l.Added
		stats.DelLines += l.Deleted
	}
	return stats, nil
}

// splitZ splits NUL-separated git output, dropping the trailing empty field
// left by the final terminator.
func splitZ(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, "\x00")
	if n := len(parts); n > 0 && parts[n-1] == "" {
		parts = parts[:n-1]
	}
	return parts
}

package environ

import (
	"errors"
	"fmt"
	"strings"

	dagger "dagger.io/dagger/core"

	"github.com/verdverm/veg/pkg/yagu"
)

// emptyTreeHash is git's empty tree object, used as the diff base for a
// repository that has no commits yet.
const emptyTreeHash = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// ErrNotGitRepo reports an environ whose workdir is not a git repository.
// ErrNoGit reports an environ without a git binary. Both mean "no git info",
// not a failure worth surfacing to the user.
var (
	ErrNotGitRepo = errors.New("not a git repository")
	ErrNoGit      = errors.New("git not available in environ")
)

// GitWorktree is a snapshot of an environ's working tree relative to git HEAD:
// the branch plus counts of changed files and lines.
type GitWorktree struct {
	Branch string
	yagu.GitFileStats
}

// GitStats reports the working tree state of an environ relative to git HEAD.
//
// This is how a freshly created environ reports changes at all. Dagger diffs
// compare image layers, and a new environ's genesis version already contains
// the checked-out tree, so every Dagger diff against it is empty while git
// still sees the user's uncommitted work.
//
// Results are NOT immutable: the working tree changes between versions and can
// change underneath one, so callers must recompute rather than cache per pair.
// Command layers chain into one another but are never published, so the
// environ is left exactly as found.
func (le *localEnviron) GitStats(envUri string) (*GitWorktree, error) {
	_, c, err := le.LookupEnviron(envUri)
	if err != nil {
		return nil, fmt.Errorf("while looking up environment(%s): %w", envUri, err)
	}

	branch, err := le.gitCmd(c, "symbolic-ref", "--short", "-q", "HEAD").Branch()
	if err != nil {
		return nil, classifyGitError(err)
	}
	if branch == "" {
		// Detached HEAD: fall back to the short commit.
		if sha, err := le.gitCmd(c, "rev-parse", "--short", "HEAD").Stdout(); err == nil {
			branch = strings.TrimSpace(sha)
		}
	}

	ws := &GitWorktree{Branch: branch}

	// Diff base: HEAD once it exists, otherwise the empty tree.
	base := emptyTreeHash
	if _, err := le.gitCmd(c, "rev-parse", "--verify", "-q", "HEAD").Stdout(); err == nil {
		base = "HEAD"
	}

	// Intent-to-add makes untracked files visible to diff so their lines and
	// paths are counted. Best effort: it can fail on submodule gitlinks. The
	// resulting layer feeds only the reads below and is never published, so the
	// index write is ephemeral and the environ is unchanged.
	diffFrom := c
	if added, err := le.gitCmd(c, "add", "-A", "-N", "--", ".").sync(); err == nil {
		diffFrom = added
	}

	nameStatus, err := le.gitDiffZ(diffFrom, base, "--name-status")
	if err != nil {
		return nil, classifyGitError(err)
	}
	numstat, err := le.gitDiffZ(diffFrom, base, "--numstat")
	if err != nil {
		return nil, classifyGitError(err)
	}

	stats, err := yagu.GitChangeStats(nameStatus, numstat)
	if err != nil {
		return nil, fmt.Errorf("while parsing git stats(%s): %w", envUri, err)
	}
	ws.GitFileStats = stats
	return ws, nil
}

// gitDiffZ runs one -z diff of the given base, whose paths stay unquoted and
// unescaped, and returns raw stdout.
func (le *localEnviron) gitDiffZ(c *dagger.Container, base string, flag string) (string, error) {
	return le.gitCmd(c, "diff", flag, "-z", base, "--", ".").Stdout()
}

// gitCmd runs one git command in the environ and captures its stdio and exit
// code. Any resulting container layer is the caller's to discard.
func (le *localEnviron) gitCmd(c *dagger.Container, args ...string) *gitResult {
	gitArgs := append([]string{
		"-c", "safe.directory=*",
		"-c", "core.quotepath=false",
	}, args...)

	res := &gitResult{}
	out, err := c.WithExec(append([]string{"git"}, gitArgs...), dagger.ContainerWithExecOpts{
		Expect:         dagger.ReturnTypeAny,
		RedirectStdout: "/veg-stdout.txt",
		RedirectStderr: "/veg-stderr.txt",
		Expand:         true,
	}).Sync(le.ctx)
	if err != nil {
		res.err = err
		return res
	}
	res.container = out

	res.exitCode, err = out.ExitCode(le.ctx)
	if err != nil {
		res.err = err
		return res
	}
	res.stdout, err = out.File("/veg-stdout.txt").Contents(le.ctx)
	if err != nil && res.exitCode == 0 {
		res.err = err
		return res
	}
	res.stderr, _ = out.File("/veg-stderr.txt").Contents(le.ctx)
	return res
}

// gitResult is one captured git invocation: the container it produced, plus
// its stdout, stderr, and exit code.
type gitResult struct {
	container *dagger.Container
	stdout    string
	stderr    string
	exitCode  int
	err       error
}

// sync returns the container for further chained execs, or an error if the
// command could not run. A nonzero exit is not an error here; the caller
// decides whether the exit code matters.
func (r *gitResult) sync() (*dagger.Container, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.container, nil
}

// Stdout returns the captured stdout, or an error if the command failed to run
// or exited nonzero.
func (r *gitResult) Stdout() (string, error) {
	if r.err != nil {
		return "", r.err
	}
	if r.exitCode != 0 {
		return "", yagu.GitExitError(r.exitCode, r.stderr)
	}
	return r.stdout, nil
}

// Branch parses a branch name out of a symbolic-ref result. A detached HEAD is
// not an error and yields "".
func (r *gitResult) Branch() (string, error) {
	if r.err != nil {
		return "", r.err
	}
	branch, err := yagu.GitBranchName(r.stdout, r.stderr, r.exitCode)
	if err != nil {
		return "", err
	}
	return branch, nil
}

// classifyGitError maps failures that just mean "this environ has no usable
// git" onto their sentinels, so plain environs are not reported as errors.
func classifyGitError(err error) error {
	if err == nil || errors.Is(err, ErrNotGitRepo) || errors.Is(err, ErrNoGit) {
		return err
	}
	if errors.Is(err, yagu.ErrNotGitRepo) {
		return ErrNotGitRepo
	}
	if msg := strings.ToLower(err.Error()); strings.Contains(msg, "executable file not found") {
		return ErrNoGit
	}
	return err
}

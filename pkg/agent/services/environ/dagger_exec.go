package environ

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"

	dagger "dagger.io/dagger/core"

	"github.com/verdverm/veg/pkg/agent/consts"
)

type ExecRequest struct {
	Script  string
	Workdir string
}

// TODO: eventually we will want ChangedPaths to be the Dagger Changeset/Diff results (we don't need the simplified list we can easily get from the more detailed)

type ExecResponse struct {
	ExitCode     int
	Stdout       string
	Stderr       string
	Status       string
	NextUri      string
	ChangedPaths []string
}

type ExecBatchResponse struct {
	Results      []ExecResponse
	NextUri      string
	ChangedPaths []string
}

func (le *localEnviron) Exec(ctx context.Context, envUri, script string) (ExecResponse, error) {
	batch, err := le.ExecBatch(ctx, envUri, []string{script}, nil)
	if err != nil {
		return ExecResponse{}, err
	}
	resp := batch.Results[0]
	resp.NextUri = batch.NextUri
	return resp, nil
}

// ExecBatch executes scripts sequentially and records a candidate environment
// URI after each filesystem-changing script. The tool decides which candidates
// may become session state.
func (le *localEnviron) ExecBatch(ctx context.Context, envUri string, scripts []string, onScript func(int, string)) (ExecBatchResponse, error) {
	resp := ExecBatchResponse{Results: make([]ExecResponse, len(scripts)), NextUri: envUri}
	for i := range resp.Results {
		resp.Results[i].Status = consts.StatusNotRun
	}
	if len(scripts) == 0 {
		return resp, nil
	}
	current, working, err := le.LookupEnviron(envUri)
	if err != nil {
		return resp, fmt.Errorf("while looking up environment(%s): %w", envUri, err)
	}
	currentURI := envUri
	for i, script := range scripts {
		before := working
		if onScript != nil {
			onScript(i, consts.StatusRunning)
		}
		resp.Results[i].Status = consts.StatusRunning
		result, err := working.WithExec([]string{"sh", "-c", script}, dagger.ContainerWithExecOpts{
			Expect: dagger.ReturnTypeAny, RedirectStdout: "/stdout.txt", RedirectStderr: "/stderr.txt", Expand: true,
		}).Sync(ctx)
		if err != nil {
			return resp, fmt.Errorf("exec request %d: while running script: %w", i, err)
		}
		resp.Results[i].ExitCode, err = result.ExitCode(ctx)
		if err != nil {
			return resp, fmt.Errorf("exec request %d: while getting exit code: %w", i, err)
		}
		resp.Results[i].Stdout, err = result.File("/stdout.txt").Contents(ctx)
		if err != nil {
			return resp, fmt.Errorf("exec request %d: while getting stdout: %w", i, err)
		}
		resp.Results[i].Stderr, err = result.File("/stderr.txt").Contents(ctx)
		if err != nil {
			return resp, fmt.Errorf("exec request %d: while getting stderr: %w", i, err)
		}
		resp.Results[i].Status = consts.StatusOK
		if resp.Results[i].ExitCode != 0 {
			resp.Results[i].Status = consts.StatusError
		}
		if onScript != nil {
			onScript(i, resp.Results[i].Status)
		}
		working = result
		changedPaths, err := le.filesystemChanges(ctx, before, working)
		if err != nil {
			return resp, fmt.Errorf("exec request %d: %w", i, err)
		}
		resp.Results[i].ChangedPaths = changedPaths
		if len(changedPaths) > 0 {
			currentURI, err = le.publishBatch(currentURI, working)
			if err != nil {
				return resp, err
			}
		}
		resp.Results[i].NextUri = currentURI
		resp.ChangedPaths = append(resp.ChangedPaths, changedPaths...)
	}
	sort.Strings(resp.ChangedPaths)
	resp.NextUri = currentURI
	if len(resp.ChangedPaths) == 0 {
		// Keep the live container under the current tag for no-op execution.
		le.mx.Lock()
		le.containers[current.Eid+":"+current.Tag] = working
		le.mx.Unlock()
		if current.Eid == "" || current.Tag == "" {
			if err := le.persistEnviron(envUri, &current, working); err != nil {
				return resp, fmt.Errorf("exec batch: recording unchanged environment(%s): %w", envUri, err)
			}
		}
	}
	return resp, nil
}

var execRedirects = map[string]bool{"stdout.txt": true, "stderr.txt": true}

func normalizeChangedPath(workdir, item string) string {
	item = strings.ReplaceAll(item, "\\", "/")
	if strings.HasPrefix(item, "/") {
		return path.Clean(item)
	}
	if workdir == "" {
		workdir = "/work"
	}
	return path.Clean(path.Join(workdir, item))
}

// filesystemChanges enumerates added, modified, and removed paths relative to
// the container workdir and returns full container-absolute paths. Exec
// redirect files are output transport, not user changes.
func (le *localEnviron) filesystemChanges(ctx context.Context, base, working *dagger.Container) ([]string, error) {
	workdir, err := working.Workdir(ctx)
	if err != nil || workdir == "" {
		workdir = "/work"
	}
	changes := working.Directory(".").Changes(base.Directory("."))
	seen := make(map[string]bool)
	var changed []string
	for _, paths := range []func(context.Context) ([]string, error){changes.AddedPaths, changes.ModifiedPaths, changes.RemovedPaths} {
		items, err := paths(ctx)
		if err != nil {
			return nil, fmt.Errorf("while enumerating filesystem changes: %w", err)
		}
		for _, item := range items {
			normalized := normalizeChangedPath(workdir, item)
			if execRedirects[path.Base(normalized)] && (strings.TrimPrefix(normalized, "/") == path.Base(normalized) || path.Dir(normalized) == workdir) {
				continue
			}
			if seen[normalized] {
				continue
			}
			seen[normalized] = true
			changed = append(changed, normalized)
		}
	}
	sort.Strings(changed)
	return changed, nil
}

func (le *localEnviron) hasFilesystemChanges(ctx context.Context, base, working *dagger.Container) (bool, error) {
	paths, err := le.filesystemChanges(ctx, base, working)
	return len(paths) > 0, err
}

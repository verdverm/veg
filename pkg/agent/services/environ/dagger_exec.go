package environ

import (
	"context"
	"fmt"
	"strings"

	dagger "dagger.io/dagger/core"
)

type ExecRequest struct {
	Script  string
	Workdir string
	// ... what else might we want to expose generally and to an agent
}

type ExecResponse struct {
	ExitCode int
	Stdout   string
	Stderr   string
	Status   string
	NextUri  string
}

type ExecBatchResponse struct {
	Results []ExecResponse
	NextUri string
}

// Exec runs one script while preserving the original service API.
func (le *localEnviron) Exec(ctx context.Context, envUri, script string) (ExecResponse, error) {
	batch, err := le.ExecBatch(ctx, envUri, []string{script})
	if err != nil {
		return ExecResponse{}, err
	}
	resp := batch.Results[0]
	resp.NextUri = batch.NextUri
	return resp, nil
}

// ExecBatch executes scripts sequentially in one working container. Nonzero
// exit codes are per-request results; infrastructure failures abort the batch
// before the final container is published. The version is only bumped when the
// batch actually changed the filesystem, otherwise NextUri is envUri.
func (le *localEnviron) ExecBatch(ctx context.Context, envUri string, scripts []string) (ExecBatchResponse, error) {
	resp := ExecBatchResponse{
		Results: make([]ExecResponse, len(scripts)),
		NextUri: envUri,
	}
	for i := range resp.Results {
		resp.Results[i].Status = "not_run"
	}
	if len(scripts) == 0 {
		return resp, nil
	}

	current, working, err := le.LookupEnviron(envUri)
	if err != nil {
		return resp, fmt.Errorf("while looking up environment(%s): %w", envUri, err)
	}
	base := working

	for i, script := range scripts {
		resp.Results[i].Status = "running"
		result, err := working.
			WithExec([]string{"sh", "-c", script}, dagger.ContainerWithExecOpts{
				Expect:         dagger.ReturnTypeAny,
				RedirectStdout: "/stdout.txt",
				RedirectStderr: "/stderr.txt",
				Expand:         true,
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
		resp.Results[i].Status = "ok"
		if resp.Results[i].ExitCode != 0 {
			resp.Results[i].Status = "error"
		}
		working = result
	}

	changed, err := le.hasFilesystemChanges(ctx, base, working)
	if err != nil {
		return resp, fmt.Errorf("exec batch: %w", err)
	}
	if !changed {
		le.mx.Lock()
		le.containers[current.Eid+":"+current.Tag] = working
		le.mx.Unlock()
		return resp, nil
	}

	resp.NextUri, err = le.publishBatch(envUri, working)
	if err != nil {
		return resp, err
	}
	return resp, nil
}

// execRedirects are the per-exec stdout/stderr capture files. Every exec
// rewrites them, so they are output transport rather than an environment
// change, and are excluded when deciding whether to publish a new version.
var execRedirects = map[string]bool{
	"stdout.txt": true,
	"stderr.txt": true,
}

// hasFilesystemChanges reports whether working differs from base once the exec
// redirect files are ignored. Changeset paths may or may not carry a leading
// slash, so both forms normalize to the same key.
func (le *localEnviron) hasFilesystemChanges(ctx context.Context, base, working *dagger.Container) (bool, error) {
	changes := working.Directory(".").Changes(base.Directory("."))
	for _, paths := range []func(context.Context) ([]string, error){
		changes.AddedPaths,
		changes.ModifiedPaths,
		changes.RemovedPaths,
	} {
		p, err := paths(ctx)
		if err != nil {
			return false, fmt.Errorf("while checking for changes: %w", err)
		}
		for _, cp := range p {
			if !execRedirects[strings.TrimPrefix(cp, "/")] {
				return true, nil
			}
		}
	}
	return false, nil
}

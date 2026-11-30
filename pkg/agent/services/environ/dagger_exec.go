package environ

import (
	"fmt"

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
	NextUri  string
}

type ExecBatchResponse struct {
	Results []ExecResponse
	NextUri string
}

// Exec runs one script while preserving the original service API.
func (le *localEnviron) Exec(envUri, script string) (ExecResponse, error) {
	batch, err := le.ExecBatch(envUri, []string{script})
	if err != nil {
		return ExecResponse{}, err
	}
	resp := batch.Results[0]
	resp.NextUri = batch.NextUri
	return resp, nil
}

// ExecBatch executes scripts sequentially in one working container. Nonzero
// exit codes are per-request results; infrastructure failures abort the batch
// before the final container is published.
func (le *localEnviron) ExecBatch(envUri string, scripts []string) (ExecBatchResponse, error) {
	resp := ExecBatchResponse{NextUri: envUri}
	if len(scripts) == 0 {
		resp.Results = []ExecResponse{}
		return resp, nil
	}

	_, working, err := le.LookupEnviron(envUri)
	if err != nil {
		return resp, fmt.Errorf("while looking up environment(%s): %w", envUri, err)
	}
	working = working.WithEnvVariable("CGO_ENABLED", "1")
	resp.Results = make([]ExecResponse, len(scripts))

	const scriptHeader = "#!/bin/sh\nset -euo pipefail\n\n"
	for i, script := range scripts {
		result, err := working.
			WithExec([]string{"sh", "-c", scriptHeader + script}, dagger.ContainerWithExecOpts{
				Expect:         dagger.ReturnTypeAny,
				RedirectStdout: "/stdout.txt",
				RedirectStderr: "/stderr.txt",
				Expand:         true,
			}).Sync(le.ctx)
		if err != nil {
			return resp, fmt.Errorf("exec request %d: while running script: %w", i, err)
		}

		resp.Results[i].ExitCode, err = result.ExitCode(le.ctx)
		if err != nil {
			return resp, fmt.Errorf("exec request %d: while getting exit code: %w", i, err)
		}
		resp.Results[i].Stdout, err = result.File("/stdout.txt").Contents(le.ctx)
		if err != nil {
			return resp, fmt.Errorf("exec request %d: while getting stdout: %w", i, err)
		}
		resp.Results[i].Stderr, err = result.File("/stderr.txt").Contents(le.ctx)
		if err != nil {
			return resp, fmt.Errorf("exec request %d: while getting stderr: %w", i, err)
		}
		working = result
	}

	resp.NextUri, err = le.publishBatch(envUri, working)
	if err != nil {
		return resp, err
	}
	return resp, nil
}

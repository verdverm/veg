package exec

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	"github.com/verdverm/veg/pkg/agent/consts"
	"github.com/verdverm/veg/pkg/agent/policy"
	"github.com/verdverm/veg/pkg/agent/services/environ"
)

type ExecRequest struct {
	Script string `json:"script"`
}
type ExecResult struct {
	Index     int    `json:"index"`
	ExitCode  int    `json:"exitCode"`
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Note      string `json:"note,omitempty"`
}
type ExecArgs struct {
	Requests       []ExecRequest `json:"requests"`
	TimeoutSeconds int           `json:"timeoutSeconds,omitempty"`
}
type ExecResults struct {
	Results []ExecResult `json:"results"`
	Status  string       `json:"status,omitempty"`
	Error   string       `json:"error,omitempty"`
}

const defaultTimeout = 5 * time.Minute

func batchTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		return defaultTimeout
	}
	return time.Duration(seconds) * time.Second
}
func interruptedResults(resp environ.ExecBatchResponse, cause error) ExecResults {
	results := make([]ExecResult, 0, len(resp.Results))
	for i, result := range resp.Results {
		status := result.Status
		if status == consts.StatusRunning {
			status = consts.StatusInterrupted
		}
		if status != consts.StatusOK && status != consts.StatusError && status != consts.StatusInterrupted {
			status = consts.StatusNotRun
		}
		results = append(results, ExecResult{Index: i, ExitCode: result.ExitCode, Stdout: result.Stdout, Stderr: result.Stderr, Status: status})
	}
	return ExecResults{Results: results, Status: consts.StatusInterrupted, Error: fmt.Sprintf("exec was interrupted: %v", cause)}
}
func getAndCheckCurrEnv(ctx agent.Context) (string, error) {
	v, err := ctx.State().Get("currEnv")
	if err != nil {
		return "", fmt.Errorf("while getting currEnv from state: %w", err)
	}
	if v == nil {
		return "", fmt.Errorf("no environment, attach a filesystem or container")
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("state.currEnv is not a string")
	}
	return s, nil
}

// execResultsFromResponse reports what ran and what it emitted. It does not
// trim: deciding what the model sees belongs to the AfterTool hook, which
// still has the full result shape and the caller's limits.
func execResultsFromResponse(resp environ.ExecBatchResponse) ExecResults {
	results := ExecResults{Results: make([]ExecResult, len(resp.Results))}
	for i, result := range resp.Results {
		status := result.Status
		if status == "" {
			status = consts.StatusOK
			if result.ExitCode != 0 {
				status = consts.StatusError
			}
		}
		results.Results[i] = ExecResult{Index: i, ExitCode: result.ExitCode, Stdout: result.Stdout, Stderr: result.Stderr, Status: status}
	}
	return results
}
func Exec(name, description string, pol *policy.Policy, usage func() policy.Usage, progress func(string, int, int, string)) (tool.Tool, error) {
	return execWithRunner(name, description, pol, usage, progress, func(ctx context.Context, env string, scripts []string, progress func(int, string)) (environ.ExecBatchResponse, error) {
		return environ.Client().ExecBatch(ctx, env, scripts, progress)
	})
}

func batchUsage(f func() policy.Usage) policy.Usage {
	if f != nil {
		return f()
	}
	return policy.Usage{}
}

type batchRunner func(context.Context, string, []string, func(int, string)) (environ.ExecBatchResponse, error)

func execWithRunner(name, description string, pol *policy.Policy, usage func() policy.Usage, progress func(string, int, int, string), run batchRunner) (tool.Tool, error) {
	handler := func(ctx agent.Context, input ExecArgs) (ExecResults, error) {
		if v := pol.CheckBatch(name, len(input.Requests), batchUsage(usage)); !v.Allowed() {
			return ExecResults{}, &policy.VerdictError{Verdict: v}
		}
		currUri, err := getAndCheckCurrEnv(ctx)
		if err != nil {
			return ExecResults{}, err
		}
		scripts := make([]string, len(input.Requests))
		for i, r := range input.Requests {
			scripts[i] = r.Script
		}
		if pol.HasFilterRules() {
			return execFiltered(ctx, name, currUri, scripts, input.TimeoutSeconds, pol, progress, run)
		}
		execCtx, cancel := context.WithTimeout(ctx, batchTimeout(input.TimeoutSeconds))
		defer cancel()
		callID := ctx.FunctionCallID()
		emit := func(index, total int, status string) {
			if progress != nil {
				progress(callID, index, total, status)
			}
		}
		for i := range scripts {
			emit(i, len(scripts), consts.StatusNotRun)
		}
		resp, err := run(execCtx, currUri, scripts, func(index int, status string) { emit(index, len(scripts), status) })
		if errors.Is(execCtx.Err(), context.Canceled) || errors.Is(execCtx.Err(), context.DeadlineExceeded) {
			return interruptedResults(resp, execCtx.Err()), nil
		}
		if err != nil {
			return ExecResults{}, err
		}
		denied, _ := pol.AuthorizeExecPaths(resp.ChangedPaths)
		if len(denied) > 0 {
			paths := make([]string, len(denied))
			for i, d := range denied {
				paths[i] = d.Resource
			}
			results := execResultsFromResponse(resp)
			// The scripts ran, but their changes were refused: every element's
			// outcome is a denial, not a success.
			for j := range results.Results {
				results.Results[j].Status = consts.StatusDenied
			}
			results.Status = consts.StatusDenied
			results.Error = policy.DenialMessage(denied[0], "batch filesystem changes were not published; offending paths: "+strings.Join(paths, ", "))
			return results, nil
		}
		if err := ctx.State().Set("currEnv", resp.NextUri); err != nil {
			return ExecResults{}, err
		}
		return execResultsFromResponse(resp), nil
	}
	return functiontool.New(functiontool.Config{Name: name, Description: strings.TrimSpace(description)}, handler)
}

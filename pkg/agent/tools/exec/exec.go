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

	"github.com/verdverm/veg/pkg/agent/services/environ"
	"github.com/verdverm/veg/pkg/agent/tools/limits"
	"github.com/verdverm/veg/pkg/agent/tools/permissions"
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
		if status == environ.StatusRunning {
			status = environ.StatusInterrupted
		}
		if status != environ.StatusOK && status != environ.StatusError && status != environ.StatusInterrupted {
			status = environ.StatusNotRun
		}
		results = append(results, ExecResult{Index: i, ExitCode: result.ExitCode, Stdout: result.Stdout, Stderr: result.Stderr, Status: status})
	}
	return ExecResults{Results: results, Status: environ.StatusInterrupted, Error: fmt.Sprintf("exec was interrupted: %v", cause)}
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
func execResultsFromResponse(ctx agent.Context, policy *limits.Policy, name string, resp environ.ExecBatchResponse) ExecResults {
	results := ExecResults{Results: make([]ExecResult, len(resp.Results))}
	for i, result := range resp.Results {
		status := result.Status
		if status == "" {
			status = environ.StatusOK
			if result.ExitCode != 0 {
				status = environ.StatusError
			}
		}
		results.Results[i] = ExecResult{Index: i, ExitCode: result.ExitCode, Stdout: result.Stdout, Stderr: result.Stderr, Status: status}
		limited := policy.LimitItemOutput(ctx, name, result.Stdout+result.Stderr)
		if limited.Notice != "" {
			results.Results[i].Stdout = limited.Content
			results.Results[i].Stderr = ""
			results.Results[i].Truncated = true
			results.Results[i].Note = limited.Notice
		}
	}
	return results
}
func Exec(name, description string, policy *permissions.Policy, limitPolicy *limits.Policy, progress func(string, int, int, string)) (tool.Tool, error) {
	return execWithRunner(name, description, policy, limitPolicy, progress, func(ctx context.Context, env string, scripts []string, progress func(int, string)) (environ.ExecBatchResponse, error) {
		return environ.Client().ExecBatch(ctx, env, scripts, progress)
	})
}

type batchRunner func(context.Context, string, []string, func(int, string)) (environ.ExecBatchResponse, error)

func execWithRunner(name, description string, policy *permissions.Policy, limitPolicy *limits.Policy, progress func(string, int, int, string), run batchRunner) (tool.Tool, error) {
	handler := func(ctx agent.Context, input ExecArgs) (ExecResults, error) {
		if err := limitPolicy.CheckBatch(name, len(input.Requests)); err != nil {
			return ExecResults{}, err
		}
		currUri, err := getAndCheckCurrEnv(ctx)
		if err != nil {
			return ExecResults{}, err
		}
		scripts := make([]string, len(input.Requests))
		for i, r := range input.Requests {
			scripts[i] = r.Script
		}
		if policy.HasFilterRules() {
			return execFiltered(ctx, name, currUri, scripts, input.TimeoutSeconds, policy, limitPolicy, progress, run)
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
			emit(i, len(scripts), environ.StatusNotRun)
		}
		resp, err := run(execCtx, currUri, scripts, func(index int, status string) { emit(index, len(scripts), status) })
		if errors.Is(execCtx.Err(), context.Canceled) || errors.Is(execCtx.Err(), context.DeadlineExceeded) {
			return interruptedResults(resp, execCtx.Err()), nil
		}
		if err != nil {
			return ExecResults{}, err
		}
		denied, _ := policy.AuthorizeExecPaths(resp.ChangedPaths)
		if len(denied) > 0 {
			paths := make([]string, len(denied))
			for i, d := range denied {
				paths[i] = d.Resource
			}
			results := execResultsFromResponse(ctx, limitPolicy, name, resp)
			results.Status = environ.StatusError
			results.Error = permissions.Denial(denied[0], "batch filesystem changes were not published; offending paths: "+strings.Join(paths, ", "))["error"].(string)
			return results, nil
		}
		if err := ctx.State().Set("currEnv", resp.NextUri); err != nil {
			return ExecResults{}, err
		}
		return execResultsFromResponse(ctx, limitPolicy, name, resp), nil
	}
	return functiontool.New(functiontool.Config{Name: name, Description: strings.TrimSpace(description)}, handler)
}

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
	Index     int                 `json:"index"`
	ExitCode  int                 `json:"exitCode"`
	Stdout    string              `json:"stdout"`
	Stderr    string              `json:"stderr"`
	Status    string              `json:"status"`
	Error     string              `json:"error,omitempty"`
	Truncated bool                `json:"truncated,omitempty"`
	Note      string              `json:"note,omitempty"`
	Trace     *policy.DenialTrace `json:"trace,omitempty"`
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

type envVarsLookup func(context.Context, string) ([]string, error)

func execWithRunner(name, description string, pol *policy.Policy, usage func() policy.Usage, progress func(string, int, int, string), run batchRunner) (tool.Tool, error) {
	return execWithRunnerAndEnv(name, description, pol, usage, progress, run, func(ctx context.Context, envUri string) ([]string, error) {
		return environ.Client().EnvVars(ctx, envUri)
	})
}

func execWithRunnerAndEnv(name, description string, pol *policy.Policy, usage func() policy.Usage, progress func(string, int, int, string), run batchRunner, envVars envVarsLookup) (tool.Tool, error) {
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
			return execFilteredWithEnv(ctx, name, currUri, scripts, input.TimeoutSeconds, pol, progress, run, envVars)
		}
		execCtx, cancel := context.WithTimeout(ctx, batchTimeout(input.TimeoutSeconds))
		defer cancel()
		callID := ctx.FunctionCallID()
		emit := func(index, total int, status string) {
			if progress != nil {
				progress(callID, index, total, status)
			}
		}
		results := ExecResults{Results: make([]ExecResult, len(scripts))}
		current := currUri
		for i := range scripts {
			results.Results[i] = ExecResult{Index: i, Status: consts.StatusNotRun}
			emit(i, len(scripts), consts.StatusNotRun)
		}
		for i, script := range scripts {
			if execCtx.Err() != nil {
				for j := i; j < len(scripts); j++ {
					results.Results[j].Status = consts.StatusNotRun
				}
				results.Status = consts.StatusInterrupted
				results.Error = fmt.Sprintf("exec was interrupted: %v", execCtx.Err())
				return results, nil
			}
			var pairs []string
			if envVars != nil && pol.NeedsExecEnv() {
				var err error
				pairs, err = envVars(execCtx, current)
				if err != nil {
					return ExecResults{}, err
				}
			}
			if v := pol.AuthorizeExec(script, pairs); !v.Allowed() {
				v.Trace = stampBatchTrace(v.Trace, i, len(scripts), i)
				msg := policy.DenialMessage(v, "script refused before execution; batch stopped and later scripts were not executed")
				item := ExecResult{Index: i, Status: consts.StatusDenied, Error: msg, Trace: v.Trace}
				results.Results[i] = item
				results.Status = consts.StatusDenied
				results.Error = msg
				emit(i, len(scripts), consts.StatusDenied)
				return results, nil
			}
			emit(i, len(scripts), consts.StatusRunning)
			resp, err := run(execCtx, current, []string{script}, func(index int, status string) { emit(i+index, len(scripts), status) })
			if errors.Is(execCtx.Err(), context.Canceled) || errors.Is(execCtx.Err(), context.DeadlineExceeded) {
				if len(resp.Results) > 0 {
					item := execResultsFromResponse(resp).Results[0]
					item.Index = i
					item.Status = consts.StatusInterrupted
					results.Results[i] = item
				}
				results.Status = consts.StatusInterrupted
				results.Error = fmt.Sprintf("exec was interrupted: %v", execCtx.Err())
				return results, nil
			}
			if err != nil {
				return ExecResults{}, err
			}
			if len(resp.Results) < 1 {
				return ExecResults{}, fmt.Errorf("exec runner returned %d results for one request", len(resp.Results))
			}
			item := execResultsFromResponse(resp).Results[0]
			item.Index = i
			denied, _ := pol.AuthorizeExecPaths(resp.ChangedPaths)
			if len(denied) > 0 {
				item.Status = consts.StatusDenied
				tr := stampBatchTrace(denied[0].Trace, i, len(scripts), i)
				tr.Stage = "post_exec_fs"
				tr.Notes = append(tr.Notes, fmt.Sprintf("script passed pre-exec feature/pattern/expansion checks, then filesystem changes (%s) were refused by %s permissions and discarded", strings.Join(deniedPaths(denied), ", "), "fs_write/fs_edit/fs_del"))
				denied[0].Trace = tr
				msg := policy.DenialMessage(denied[0], "filesystem changes were not published; batch stopped and later scripts were not executed")
				item.Error = msg
				item.Trace = tr
				results.Results[i] = item
				results.Status = consts.StatusDenied
				results.Error = msg
				emit(i, len(scripts), consts.StatusDenied)
				return results, nil
			}
			results.Results[i] = item
			if resp.NextUri != "" {
				current = resp.NextUri
			}
			if err := ctx.State().Set("currEnv", current); err != nil {
				return ExecResults{}, err
			}
			emit(i, len(scripts), item.Status)
		}
		return results, nil
	}
	return functiontool.New(functiontool.Config{Name: name, Description: strings.TrimSpace(description)}, handler)
}

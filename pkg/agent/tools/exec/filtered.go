package exec

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/adk/v2/agent"

	"github.com/verdverm/veg/pkg/agent/consts"
	"github.com/verdverm/veg/pkg/agent/policy"
)

func execFiltered(ctx agent.Context, name, initial string, scripts []string, timeoutSeconds int, pol *policy.Policy, progress func(string, int, int, string), run batchRunner) (ExecResults, error) {
	return execFilteredWithEnv(ctx, name, initial, scripts, timeoutSeconds, pol, progress, run, nil)
}

func execFilteredWithEnv(ctx agent.Context, name, initial string, scripts []string, timeoutSeconds int, pol *policy.Policy, progress func(string, int, int, string), run batchRunner, envVars envVarsLookup) (ExecResults, error) {
	execCtx, cancel := context.WithTimeout(ctx, batchTimeout(timeoutSeconds))
	defer cancel()
	results := ExecResults{Results: make([]ExecResult, len(scripts))}
	current := initial
	callID := ctx.FunctionCallID()
	emit := func(index int, status string) {
		if progress != nil {
			progress(callID, index, len(scripts), status)
		}
	}
	for i := range scripts {
		results.Results[i] = ExecResult{Index: i, Status: consts.StatusNotRun}
		emit(i, consts.StatusNotRun)
	}
	interrupted := func() (ExecResults, error) {
		for i := range results.Results {
			if results.Results[i].Status == consts.StatusNotRun {
				emit(i, consts.StatusNotRun)
			}
		}
		results.Status = consts.StatusInterrupted
		results.Error = fmt.Sprintf("exec was interrupted: %v", execCtx.Err())
		return results, nil
	}
	for i, script := range scripts {
		if execCtx.Err() != nil {
			return interrupted()
		}
		emit(i, consts.StatusRunning)
		var pairs []string
		if envVars != nil && pol.NeedsExecEnv() {
			var err error
			pairs, err = envVars(execCtx, current)
			if err != nil {
				emit(i, consts.StatusError)
				return ExecResults{}, err
			}
		}
		if v := pol.AuthorizeExec(script, pairs); !v.Allowed() {
			stampBatchTrace(v.Trace, i, len(scripts), i)
			if v.Kind == policy.Filter {
				msg := policy.DenialMessage(v, fmt.Sprintf("script %d of %d filtered out before execution (%d prior script(s) ran)", i+1, len(scripts), i))
				results.Results[i] = ExecResult{Index: i, Status: consts.StatusDenied, Error: msg, Trace: v.Trace}
				emit(i, consts.StatusDenied)
				continue
			}
			msg := policy.DenialMessage(v, "script refused before execution; filesystem changes were not published and later scripts were not executed")
			results.Results[i] = ExecResult{Index: i, Status: consts.StatusDenied, Error: msg, Trace: v.Trace}
			results.Status = consts.StatusDenied
			results.Error = msg
			emit(i, consts.StatusDenied)
			return results, nil
		}
		resp, err := run(execCtx, current, []string{script}, nil)
		if errors.Is(execCtx.Err(), context.Canceled) || errors.Is(execCtx.Err(), context.DeadlineExceeded) {
			if len(resp.Results) > 0 {
				item := execResultsFromResponse(resp).Results[0]
				item.Index = i
				item.Status = consts.StatusInterrupted
				results.Results[i] = item
			} else {
				results.Results[i].Status = consts.StatusInterrupted
			}
			emit(i, consts.StatusInterrupted)
			return interrupted()
		}
		if err != nil {
			emit(i, consts.StatusError)
			return ExecResults{}, err
		}
		if len(resp.Results) != 1 {
			emit(i, consts.StatusError)
			return ExecResults{}, fmt.Errorf("exec runner returned %d results for one request", len(resp.Results))
		}
		item := execResultsFromResponse(resp).Results[0]
		item.Index = i
		denied, _ := pol.AuthorizeExecPaths(resp.ChangedPaths)
		if len(denied) > 0 {
			item.Status = consts.StatusDenied
			tr := stampBatchTrace(denied[0].Trace, i, len(scripts), i)
			tr.Stage = "post_exec_fs"
			tr.Notes = append(tr.Notes, "script passed pre-exec checks, then its filesystem changes were refused and discarded")
			denied[0].Trace = tr
			msg := policy.DenialMessage(denied[0], "filesystem changes were not published; later scripts were not executed")
			item.Error = msg
			item.Trace = tr
			results.Results[i] = item
			results.Status = consts.StatusDenied
			results.Error = msg
			emit(i, consts.StatusDenied)
			return results, nil
		}
		results.Results[i] = item
		current = resp.NextUri
		if err := ctx.State().Set("currEnv", current); err != nil {
			return ExecResults{}, err
		}
		emit(i, item.Status)
	}
	return results, nil
}

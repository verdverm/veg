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
			item.Error = policy.DenialMessage(denied[0], "filesystem changes were not published; later scripts were not executed")
			results.Results[i] = item
			results.Status = consts.StatusDenied
			results.Error = fmt.Sprintf("exec stopped at request %d; last published environment is %q", i, current)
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

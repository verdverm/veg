package exec

import (
	"fmt"
	"github.com/verdverm/veg/pkg/agent/services/environ"
	"github.com/verdverm/veg/pkg/agent/tools/permissions"
	"google.golang.org/adk/v2/agent"
)

func execFiltered(ctx agent.Context, name, initial string, scripts []string, policy *permissions.Policy, progress func(string, int, int, string), run batchRunner) (ExecResults, error) {
	results := ExecResults{Results: make([]ExecResult, len(scripts))}
	current := initial
	callID := ctx.FunctionCallID()
	for i := range scripts {
		results.Results[i] = ExecResult{Index: i, Status: environ.StatusNotRun}
		if progress != nil {
			progress(callID, i, len(scripts), environ.StatusNotRun)
		}
	}
	for i, script := range scripts {
		if progress != nil {
			progress(callID, i, len(scripts), environ.StatusRunning)
		}
		resp, err := run(ctx, current, []string{script}, nil)
		if err != nil {
			return ExecResults{}, err
		}
		item := execResultsFromResponse(name, resp).Results[0]
		item.Index = i
		denied, _ := policy.AuthorizeExecPaths(resp.ChangedPaths)
		if len(denied) > 0 {
			item.Status = environ.StatusError
			item.Error = permissions.Denial(denied[0], "filesystem changes were not published; later scripts were not executed")["error"].(string)
			results.Results[i] = item
			results.Status = environ.StatusError
			results.Error = fmt.Sprintf("exec stopped at request %d; last published environment is %q", i, current)
			return results, nil
		}
		results.Results[i] = item
		current = resp.NextUri
		if err := ctx.State().Set("currEnv", current); err != nil {
			return ExecResults{}, err
		}
		if progress != nil {
			progress(callID, i, len(scripts), item.Status)
		}
	}
	return results, nil
}

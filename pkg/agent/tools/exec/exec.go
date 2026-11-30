package exec

import (
	"fmt"
	"strings"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	"github.com/verdverm/veg/pkg/agent/services/environ"
)

type ExecRequest struct {
	Script string `json:"script"`
}

type ExecResult struct {
	Index    int    `json:"index"`
	ExitCode int    `json:"exitCode"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
}

type ExecArgs struct {
	Requests []ExecRequest `json:"requests"`
}

type ExecResults struct {
	Results []ExecResult `json:"results"`
}

func getAndCheckCurrEnv(ctx agent.Context) (string, error) {
	currUri, err := ctx.State().Get("currEnv")
	if err != nil {
		return "", fmt.Errorf("while getting currEnv from state: %w", err)
	}
	if currUri == nil {
		return "", fmt.Errorf("no environment, attach a filesystem or container")
	}
	currStr, ok := currUri.(string)
	if !ok {
		return "", fmt.Errorf("state.currEnv is not a string")
	}
	return currStr, nil
}

func Exec(name, description string) (tool.Tool, error) {
	handler := func(ctx agent.Context, input ExecArgs) (ExecResults, error) {
		currUri, err := getAndCheckCurrEnv(ctx)
		if err != nil {
			return ExecResults{}, err
		}
		scripts := make([]string, len(input.Requests))
		for i, request := range input.Requests {
			scripts[i] = request.Script
		}
		resp, err := environ.Client().ExecBatch(currUri, scripts)
		if err != nil {
			return ExecResults{}, err
		}
		if err := ctx.State().Set("currEnv", resp.NextUri); err != nil {
			return ExecResults{}, err
		}

		results := ExecResults{Results: make([]ExecResult, len(resp.Results))}
		for i, result := range resp.Results {
			status := "ok"
			if result.ExitCode != 0 {
				status = "error"
			}
			results.Results[i] = ExecResult{
				Index:    i,
				ExitCode: result.ExitCode,
				Stdout:   result.Stdout,
				Stderr:   result.Stderr,
				Status:   status,
			}
		}
		return results, nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

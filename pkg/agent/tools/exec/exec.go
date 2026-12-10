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
	// TimeoutSeconds bounds the whole batch. Zero or negative uses defaultTimeout.
	TimeoutSeconds int `json:"timeoutSeconds,omitempty"`
}

type ExecResults struct {
	Results []ExecResult `json:"results"`
	Status  string       `json:"status,omitempty"`
	Error   string       `json:"error,omitempty"`
}

// defaultTimeout bounds a single exec batch so a hung script cannot pin a
// session forever. A user interrupt cancels the batch regardless.
const defaultTimeout = 5 * time.Minute

func batchTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		return defaultTimeout
	}
	return time.Duration(seconds) * time.Second
}

// interruptedResults reports the batch as interrupted and keeps the output of
// requests that finished, so the model can see partial progress.
func interruptedResults(resp environ.ExecBatchResponse, cause error) ExecResults {
	results := make([]ExecResult, 0, len(resp.Results))
	for i, result := range resp.Results {
		if result.Status == environ.StatusRunning {
			results = append(results, ExecResult{
				Index:  i,
				Status: environ.StatusInterrupted,
			})
			continue
		}
		if result.Status != environ.StatusOK && result.Status != environ.StatusError {
			results = append(results, ExecResult{
				Index:  i,
				Status: environ.StatusNotRun,
			})
			continue
		}
		results = append(results, ExecResult{
			Index:    i,
			ExitCode: result.ExitCode,
			Stdout:   result.Stdout,
			Stderr:   result.Stderr,
			Status:   result.Status,
		})
	}
	return ExecResults{
		Results: results,
		Status:  environ.StatusInterrupted,
		Error:   fmt.Sprintf("exec was interrupted: %v", cause),
	}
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

func Exec(name, description string, progress func(string, int, int, string)) (tool.Tool, error) {
	handler := func(ctx agent.Context, input ExecArgs) (ExecResults, error) {
		if err := limits.CheckBatch(name, len(input.Requests)); err != nil {
			return ExecResults{}, err
		}
		currUri, err := getAndCheckCurrEnv(ctx)
		if err != nil {
			return ExecResults{}, err
		}
		scripts := make([]string, len(input.Requests))
		for i, request := range input.Requests {
			scripts[i] = request.Script
		}
		execCtx, cancel := context.WithTimeout(ctx, batchTimeout(input.TimeoutSeconds))
		defer cancel()

		callID := ctx.FunctionCallID()
		emit := func(index, total int, status string) {
			if progress != nil {
				progress(callID, index, total, status)
			}
		}

		// Seed every script as pending so a long batch shows its full shape
		// before any script finishes.
		if progress != nil {
			for i := range scripts {
				emit(i, len(scripts), environ.StatusNotRun)
			}
		}

		resp, err := environ.Client().ExecBatch(execCtx, currUri, scripts, func(index int, status string) {
			emit(index, len(scripts), status)
		})
		if progress != nil {
			for i, result := range resp.Results {
				status := result.Status
				if errors.Is(execCtx.Err(), context.Canceled) || errors.Is(execCtx.Err(), context.DeadlineExceeded) {
					if status == environ.StatusRunning || status == environ.StatusNotRun {
						status = environ.StatusInterrupted
					}
				}
				emit(i, len(resp.Results), status)
			}
		}
		if errors.Is(execCtx.Err(), context.Canceled) || errors.Is(execCtx.Err(), context.DeadlineExceeded) {
			// currEnv is deliberately left alone: an aborted batch never
			// published a version, so the session keeps its last good state.
			return interruptedResults(resp, execCtx.Err()), nil
		}
		if err != nil {
			return ExecResults{}, err
		}
		if err := ctx.State().Set("currEnv", resp.NextUri); err != nil {
			return ExecResults{}, err
		}

		results := ExecResults{Results: make([]ExecResult, len(resp.Results))}
		for i, result := range resp.Results {
			status := result.Status
			if status == "" {
				status = environ.StatusOK
				if result.ExitCode != 0 {
					status = environ.StatusError
				}
			}
			results.Results[i] = ExecResult{
				Index:    i,
				ExitCode: result.ExitCode,
				Stdout:   result.Stdout,
				Stderr:   result.Stderr,
				Status:   status,
			}
			// A script that prints more than the limit gets its stdout dropped:
			// the excess never reaches the context.
			if err := limits.CheckItemOutput(name, result.Stdout+result.Stderr); err != nil {
				results.Results[i].Stdout = ""
				results.Results[i].Stderr = result.Stderr
				results.Results[i].Status = environ.StatusError
				results.Results[i].Error = err.Error()
			}
		}
		return results, nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

// Package limits checks how much tool output a model can pull into the
// session context.
package limits

import (
	"encoding/json"
	"fmt"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
)

// TODO, we really want more specific feedback per tool call type
// const defaultGuidance = "This tool result was withheld before reaching the context. Reply with a more targeted request: narrow glob/grep patterns, name specific paths, batch at most maxBatchRequests items, and read line ranges (startLine/endLine) instead of whole files."

// LimitError describes a configured limit that a tool request or result exceeded.
type LimitError struct {
	Kind     string
	ToolName string
	Value    int
	Limit    int
	Dropped  int
}

func (e *LimitError) Error() string {
	var detail string
	switch e.Kind {
	case "maxBatchRequests":
		detail = fmt.Sprintf("%s received %d requests, max is %d", e.ToolName, e.Value, e.Limit)
	case "maxOutputBytes":
		detail = fmt.Sprintf("%s output of %d bytes exceeds the %d byte limit - be more careful with tool call output, adjust arguments or approach", e.ToolName, e.Value, e.Limit)
	case "maxTurnOutputBytes":
		detail = fmt.Sprintf("tool output of %d bytes exceeds the %d byte per-turn budget - pause work, summarize progress for the user, and end your turn", e.Value, e.Limit)
	case "maxToolCalls":
		detail = fmt.Sprintf("%d tool calls requested, max is %d; the last %d were dropped and did not run", e.Value, e.Limit, e.Dropped)
	default:
		detail = fmt.Sprintf("%s value %d exceeds limit %d", e.Kind, e.Value, e.Limit)
	}
	return fmt.Sprintf("limit exceeded (%s): %s", e.Kind, detail)
}

var limits = config.DefaultToolLimits()

// Configure resolves the active limits once during program startup.
func Configure(l config.ToolLimits) {
	limits = config.MergeToolLimits(config.DefaultToolLimits(), l)
}

// Get returns the limits resolved during startup.
func Get() config.ToolLimits {
	return limits
}

func allowed(n, max int) bool {
	return max <= 0 || n <= max
}

// CheckBatch bounds the size of a batch tool's requests array.
func CheckBatch(toolName string, n int) error {
	max := Get().MaxBatchRequests
	if allowed(n, max) {
		return nil
	}
	return &LimitError{Kind: "maxBatchRequests", ToolName: toolName, Value: n, Limit: max}
}

// CheckItemOutput bounds a single request's output for a tool.
func CheckItemOutput(toolName, output string) error {
	max := outputLimit(toolName)
	if allowed(len(output), max) {
		return nil
	}
	return &LimitError{Kind: "maxOutputBytes", ToolName: toolName, Value: len(output), Limit: max}
}

func outputLimit(toolName string) int {
	l := Get()
	if max, ok := l.OutputLimits[toolName]; ok {
		return max
	}
	return l.MaxOutputBytes
}

// NoteFullRead is retained for compatibility; whole-file reads have no separate limit.
func NoteFullRead(string, string) error {
	return nil
}

// RecordOutput checks output against the configured output budget without
// retaining per-invocation state.
func RecordOutput(_ string, size int) error {
	max := Get().MaxTurnOutputBytes
	if allowed(size, max) {
		return nil
	}
	return &LimitError{Kind: "maxTurnOutputBytes", Value: size, Limit: max}
}

func withheld(err error) map[string]any {
	return map[string]any{
		"status": "error",
		"error":  err.Error(),
	}
}

// GuardBatchArgs rejects oversized requests arrays for any tool that takes a
// requests argument, before the tool runs.
func GuardBatchArgs(toolName string, args map[string]any) map[string]any {
	reqs, ok := args["requests"].([]any)
	if !ok {
		return nil
	}
	if err := CheckBatch(toolName, len(reqs)); err != nil {
		return withheld(err)
	}
	return nil
}

// GuardToolResult checks a tool result against the output budget. It returns a
// replacement response when the result cannot be measured or must be withheld.
func GuardToolResult(invocationID string, result map[string]any) map[string]any {
	if result == nil {
		return nil
	}
	size, err := resultSize(result)
	if err != nil {
		return withheld(fmt.Errorf("measure tool result: %w", err))
	}
	if err := RecordOutput(invocationID, size); err != nil {
		return withheld(err)
	}
	return nil
}

func resultSize(result map[string]any) (int, error) {
	encoded, err := json.Marshal(result)
	if err != nil {
		return 0, fmt.Errorf("marshal tool result: %w", err)
	}
	return len(encoded), nil
}

// LimitToolCalls bounds the number of tool calls in one model message. Excess
// calls are omitted from a copy of the response.
func LimitToolCalls(resp *model.LLMResponse) *model.LLMResponse {
	if resp == nil || resp.Partial || resp.Content == nil {
		return nil
	}
	max := Get().MaxToolCalls
	if max <= 0 {
		return nil
	}

	calls := 0
	for _, part := range resp.Content.Parts {
		if part.FunctionCall != nil {
			calls++
		}
	}
	if allowed(calls, max) {
		return nil
	}

	kept := make([]*genai.Part, 0, len(resp.Content.Parts)-(calls-max)+1)
	seen := 0
	for _, part := range resp.Content.Parts {
		if part.FunctionCall != nil {
			seen++
			if seen > max {
				continue
			}
		}
		kept = append(kept, part)
	}
	err := &LimitError{Kind: "maxToolCalls", Value: calls, Limit: max, Dropped: calls - max}
	kept = append(kept, &genai.Part{Text: err.Error()})

	limited := *resp
	content := *resp.Content
	content.Parts = kept
	limited.Content = &content
	return &limited
}

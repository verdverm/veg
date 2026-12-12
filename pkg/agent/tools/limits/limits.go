// Package limits checks how much work and tool output a model can pull into
// the session context.
package limits

import (
	"encoding/json"
	"fmt"
	"log"
	"sync"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
)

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
		detail = fmt.Sprintf("%s received %d requests, max is %d; split the work into smaller batches", e.ToolName, e.Value, e.Limit)
	case "maxOutputBytes":
		detail = fmt.Sprintf("%s output of %d bytes exceeds the %d byte limit; be more careful with tool call output, adjust arguments or approach", e.ToolName, e.Value, e.Limit)
	case "maxTokensPerTurn":
		detail = fmt.Sprintf("%d tokens used, max is %d; pause work, summarize progress for the user, and end your turn", e.Value, e.Limit)
	case "maxToolCalls":
		detail = fmt.Sprintf("%d tool calls used this turn, max is %d; the last %d were dropped and did not run; pause work, summarize progress for the user, and end your turn", e.Value, e.Limit, e.Dropped)
	default:
		detail = fmt.Sprintf("%s value %d exceeds limit %d", e.Kind, e.Value, e.Limit)
	}
	return fmt.Sprintf("limit exceeded (%s): %s", e.Kind, detail)
}

// limits is resolved once from the read-only application configuration.
var limits = config.DefaultToolLimits()

// Configure resolves the active limits during program startup.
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

func checkBatch(toolName string, args map[string]any) error {
	reqs, ok := args["requests"].([]any)
	if !ok {
		return nil
	}
	max := Get().MaxBatchRequests
	if allowed(len(reqs), max) {
		return nil
	}
	return &LimitError{Kind: "maxBatchRequests", ToolName: toolName, Value: len(reqs), Limit: max}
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

// turnUsage is mutable invocation state, unlike the read-only configuration.
type turnUsage struct {
	tokens    int
	toolCalls int
}

var (
	turnMu sync.Mutex
	turns  = map[string]*turnUsage{}
)

func usageFor(invocationID string) *turnUsage {
	turnMu.Lock()
	defer turnMu.Unlock()
	usage := turns[invocationID]
	if usage == nil {
		usage = new(turnUsage)
		turns[invocationID] = usage
	}
	return usage
}

// RecordUsage adds a model response's token usage to the invocation. It returns
// a limit error once the cumulative token budget has been spent.
func RecordUsage(invocationID string, resp *model.LLMResponse) error {
	if resp == nil || resp.UsageMetadata == nil {
		return nil
	}
	usage := usageFor(invocationID)
	usage.tokens += int(resp.UsageMetadata.TotalTokenCount)
	max := Get().MaxTokensPerTurn
	if allowed(usage.tokens, max) {
		return nil
	}
	return &LimitError{Kind: "maxTokensPerTurn", Value: usage.tokens, Limit: max}
}

func withheld(err error) map[string]any {
	return map[string]any{
		"status": "error",
		"error":  err.Error(),
	}
}

// GuardBatchArgs rejects oversized requests arrays before a tool runs.
func GuardBatchArgs(toolName string, args map[string]any) map[string]any {
	if err := checkBatch(toolName, args); err != nil {
		return withheld(err)
	}
	return nil
}

// GuardToolResult is the final output-size check. Measurement failures pass the
// real tool result through rather than hiding it behind an encoding error.
func GuardToolResult(toolName string, result map[string]any) map[string]any {
	if result == nil {
		return nil
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		log.Printf("measure %s tool result: %v", toolName, err)
		return nil
	}
	max := outputLimit(toolName)
	if allowed(len(encoded), max) {
		return nil
	}
	return withheld(&LimitError{Kind: "maxOutputBytes", ToolName: toolName, Value: len(encoded), Limit: max})
}

// LimitToolCalls adds the calls in this model response to the invocation's
// total. Excess calls are omitted from a copy of the response.
func LimitToolCalls(invocationID string, resp *model.LLMResponse) *model.LLMResponse {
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
	usage := usageFor(invocationID)
	previous := usage.toolCalls
	usage.toolCalls += calls
	if allowed(usage.toolCalls, max) {
		return nil
	}

	remaining := max - previous
	if remaining < 0 {
		remaining = 0
	}
	kept := make([]*genai.Part, 0, len(resp.Content.Parts)-(calls-remaining)+1)
	seen := 0
	for _, part := range resp.Content.Parts {
		if part.FunctionCall != nil {
			seen++
			if seen > remaining {
				continue
			}
		}
		kept = append(kept, part)
	}
	err := &LimitError{Kind: "maxToolCalls", Value: usage.toolCalls, Limit: max, Dropped: calls - remaining}
	kept = append(kept, &genai.Part{Text: err.Error()})

	limited := *resp
	content := *resp.Content
	content.Parts = kept
	limited.Content = &content
	return &limited
}

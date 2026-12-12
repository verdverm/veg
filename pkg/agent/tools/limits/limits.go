// Package limits checks how much work and tool output a model can pull into
// the session context.
package limits

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/models"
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
	case "maxOutputTokens":
		detail = fmt.Sprintf("%s output of %d tokens exceeds the %d token limit; be more careful with tool call output, adjust arguments or approach", e.ToolName, e.Value, e.Limit)
	case "maxTokensPerTurn":
		detail = fmt.Sprintf("%d tokens used, max is %d; pause work, summarize progress for the user, and end your turn", e.Value, e.Limit)
	case "maxToolCalls":
		if e.ToolName != "" {
			detail = fmt.Sprintf("%s called %d times this turn, max is %d; choose a different tool or approach", e.ToolName, e.Value, e.Limit)
		} else {
			detail = fmt.Sprintf("%d tool calls used this turn, max is %d; the last %d were dropped and did not run; pause work, summarize progress for the user, and end your turn", e.Value, e.Limit, e.Dropped)
		}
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

var tokenizer models.Tokenizer

// SetTokenizer selects the model tokenizer during agent construction.
func SetTokenizer(t models.Tokenizer) {
	tokenizer = t
}

func countTokens(ctx context.Context, text string) (int, error) {
	if tokenizer == nil {
		return 0, fmt.Errorf("no model tokenizer configured")
	}
	return tokenizer.CountTokens(ctx, text)
}

func allowed(n, max int) bool {
	return max <= 0 || n <= max
}

func toolLimits(toolName string) config.ToolLimits {
	l := Get()
	return config.MergeToolLimits(l, l.Tools[toolName])
}

func checkBatch(toolName string, args map[string]any) error {
	reqs, ok := args["requests"].([]any)
	if !ok {
		return nil
	}
	max := toolLimits(toolName).MaxBatchRequests
	if allowed(len(reqs), max) {
		return nil
	}
	return &LimitError{Kind: "maxBatchRequests", ToolName: toolName, Value: len(reqs), Limit: max}
}

// CheckItemOutput bounds a single request's output for a tool.
func CheckItemOutput(ctx context.Context, toolName, output string) error {
	max := toolLimits(toolName).MaxOutputTokens
	tokens, err := countTokens(ctx, output)
	if err != nil {
		log.Printf("measure %s tool output: %v", toolName, err)
		return nil
	}
	if allowed(tokens, max) {
		return nil
	}
	return &LimitError{Kind: "maxOutputTokens", ToolName: toolName, Value: tokens, Limit: max}
}

// CheckToolCall enforces the invocation's call budget for one tool.
func CheckToolCall(invocationID, toolName string) error {
	max := toolLimits(toolName).MaxToolCalls
	if max <= 0 {
		return nil
	}
	usage := usageFor(invocationID)
	usage.byTool[toolName]++
	if allowed(usage.byTool[toolName], max) {
		return nil
	}
	return &LimitError{Kind: "maxToolCalls", ToolName: toolName, Value: usage.byTool[toolName], Limit: max}
}

// turnUsage is mutable invocation state, unlike the read-only configuration.
type turnUsage struct {
	tokens        int
	historyTokens int
	toolCalls     int
	byTool        map[string]int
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
		usage = &turnUsage{byTool: make(map[string]int)}
		turns[invocationID] = usage
	}
	return usage
}

// CheckRequestTokens stops an invocation before its next model call when the
// assembled session history has exhausted the turn budget.
func CheckRequestTokens(ctx context.Context, invocationID string, req *model.LLMRequest) *model.LLMResponse {
	if req == nil {
		return nil
	}
	max := Get().MaxTokensPerTurn
	if max <= 0 {
		return nil
	}
	usage := usageFor(invocationID)
	encoded, err := json.Marshal(req.Contents)
	if err != nil {
		log.Printf("measure session history: %v", err)
		return nil
	}
	tokens, err := countTokens(ctx, string(encoded))
	if err != nil {
		log.Printf("tokenize session history: %v", err)
		return nil
	}
	usage.historyTokens = tokens
	if allowed(usage.tokens+usage.historyTokens, max) {
		return nil
	}
	err = &LimitError{Kind: "maxTokensPerTurn", Value: usage.tokens + usage.historyTokens, Limit: max}
	return &model.LLMResponse{Content: &genai.Content{
		Role:  genai.RoleModel,
		Parts: []*genai.Part{{Text: err.Error()}},
	}}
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
func GuardToolResult(ctx context.Context, toolName string, result map[string]any) map[string]any {
	if result == nil {
		return nil
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		log.Printf("measure %s tool result: %v", toolName, err)
		return nil
	}
	max := toolLimits(toolName).MaxOutputTokens
	tokens, err := countTokens(ctx, string(encoded))
	if err != nil {
		log.Printf("tokenize %s tool result: %v", toolName, err)
		return nil
	}
	if allowed(tokens, max) {
		return nil
	}
	return withheld(&LimitError{Kind: "maxOutputTokens", ToolName: toolName, Value: tokens, Limit: max})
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

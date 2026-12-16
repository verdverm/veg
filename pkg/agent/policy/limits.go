package policy

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/adk/v2/model"

	"github.com/verdverm/veg/pkg/agent/config"
)

// defaultGuidance is the guidance suffix for limits the model can answer by
// changing what it requests. Stops on session/turn budgets are not that kind
// of limit: the model cannot make a spent budget cheaper by paging, so those
// notices carry no default guidance.
const defaultGuidance = "Reply with a more targeted request: narrow glob/grep patterns, name specific paths, batch at most maxBatchSize items, and read line ranges (startLine/endLine) instead of whole files."

func defaultGuidanceFor(scope, limit string) string {
	if limit == "maxTurns" || limit == "maxSteps" {
		return ""
	}
	if scope == "tools" && limit == "maxToolCalls" {
		return ""
	}
	return defaultGuidance
}

func allowed(n int, max *int) bool { return max == nil || *max < 0 || n <= *max }

func limitValue(max *int) int {
	if max == nil {
		return -1
	}
	return *max
}

// --- tool-level limits ------------------------------------------------------

// toolLimits resolves the per-tool limits for a tool: the tool-level defaults,
// then each matching selector from least to most specific.
func (p *Policy) toolLimits(tool string) config.UnitLimits {
	out := p.limits.limits.Tools.Limits
	for _, name := range config.OrderedToolSelectors(tool, p.limits.selectors) {
		if sel := p.limits.selectors[name]; sel != nil {
			if sel.limits.MaxOutputTokens != nil {
				out.MaxOutputTokens = sel.limits.MaxOutputTokens
			}
			if sel.limits.MaxBatchSize != nil {
				out.MaxBatchSize = sel.limits.MaxBatchSize
			}
			if sel.limits.MaxToolCalls != nil {
				out.MaxToolCalls = sel.limits.MaxToolCalls
			}
		}
	}
	return out
}

// BatchSize reports how many of n batch elements may run under the tool scope.
func (p *Policy) BatchSize(tool string, n int) int {
	max := limitValue(p.toolLimits(tool).MaxBatchSize)
	if max < 0 || n < max {
		return n
	}
	return max
}

// CheckBatch reports whether a batch of n elements is permitted.
func (p *Policy) CheckBatch(tool string, n int) error {
	max := p.toolLimits(tool).MaxBatchSize
	if allowed(n, max) {
		return nil
	}
	return fmt.Errorf("%s", p.notice("tools", "maxBatchSize", tool, fmt.Sprintf("%s received %d requests, max is %d", tool, n, *max)))
}

// OutputResult retains the bounded prefix and describes what was removed.
type OutputResult struct {
	Content  string
	Notice   string
	Original int
	Kept     int
}

// LimitItemOutput bounds one tool result (a single call or batch element) to
// the tool's output-token limit, reporting what was kept and why.
func (p *Policy) LimitItemOutput(ctx context.Context, tool, output string) OutputResult {
	return p.truncate(ctx, "tools", tool, output, p.toolLimits(tool).MaxOutputTokens, "tool")
}

func (p *Policy) truncate(ctx context.Context, scope, tool, output string, max *int, kind string) OutputResult {
	if p.truncator == nil || max == nil || *max < 0 {
		return OutputResult{Content: output}
	}
	kept, count, original, err := p.truncator.Truncate(ctx, output, *max)
	if err != nil {
		return OutputResult{Content: output}
	}
	result := OutputResult{Content: kept, Original: original, Kept: count}
	if original > count {
		result.Notice = p.notice(scope, "maxOutputTokens", tool, fmt.Sprintf("%s %s output kept %d of %d tokens", tool, kind, count, original))
	}
	return result
}

// LimitText bounds one model response part to the step-scope output limit.
func (p *Policy) LimitText(ctx context.Context, text string) OutputResult {
	return p.truncate(ctx, "step", "model", text, p.limits.limits.Step.MaxOutputTokens, "step")
}

// CountTokens measures text in the policy's token unit. It returns 0 when no
// truncator is configured, so callers that budget by count treat the text as
// free rather than failing.
func (p *Policy) CountTokens(ctx context.Context, text string) int {
	if p.truncator == nil {
		return 0
	}
	count, err := p.truncator.CountTokens(ctx, text)
	if err != nil {
		return 0
	}
	return count
}

// --- pure cumulative checks -------------------------------------------------

// CheckSession is the invocation admission check. It inspects only the
// session and turn scopes over the supplied usage; nothing has run yet in this
// invocation.
func (p *Policy) CheckSession(u Usage) Verdict {
	l := p.limits.limits
	if !allowed(u.Session.Turns, l.Session.MaxTurns) {
		return p.stop("session", "maxTurns", "", fmt.Sprintf("session already has %d user/assistant turns, max is %d", u.Session.Turns, limitValue(l.Session.MaxTurns)))
	}
	if !allowed(u.Session.Steps, l.Session.MaxSteps) {
		return p.stop("session", "maxSteps", "", fmt.Sprintf("session reached its %d step budget", limitValue(l.Session.MaxSteps)))
	}
	if !allowed(u.Session.OutputTokens, l.Session.MaxOutputTokens) {
		return p.stop("session", "maxOutputTokens", "", fmt.Sprintf("session already used %d output tokens, max is %d", u.Session.OutputTokens, limitValue(l.Session.MaxOutputTokens)))
	}
	return allowVerdict()
}

// ResponseUsage derives the delta a not-yet-persisted model response will
// contribute. A model response is one round trip, so it is always one step;
// its parts (text, thinking, and any pending function calls) carry output
// tokens. Pending calls are not completed call pairs and are counted by
// CheckModelResponse from the calls themselves.
func ResponseUsage(resp *model.LLMResponse) ScopeUsage {
	delta := ScopeUsage{ToolCalls: map[string]int{}}
	if resp == nil || resp.Partial {
		return delta
	}
	delta.Steps = 1
	if resp.UsageMetadata != nil {
		delta.OutputTokens = int(resp.UsageMetadata.CandidatesTokenCount + resp.UsageMetadata.ThoughtsTokenCount)
	}
	return delta
}

// callCount reports how many tool calls a model response requests.
func callCount(resp *model.LLMResponse) int {
	if resp == nil || resp.Content == nil {
		return 0
	}
	n := 0
	for _, part := range resp.Content.Parts {
		if part != nil && part.FunctionCall != nil {
			n++
		}
	}
	return n
}

// CheckModelResponse checks a complete model response against the session and
// turn scopes, given the usage committed so far. Individual tool calls and
// their results are assumed to have been bounded when they ran.
func (p *Policy) CheckModelResponse(resp *model.LLMResponse, u Usage) Verdict {
	if resp == nil || resp.Partial {
		return allowVerdict()
	}
	l := p.limits.limits
	delta := ResponseUsage(resp)
	if !allowed(u.Session.Steps+delta.Steps, l.Session.MaxSteps) {
		return p.stop("session", "maxSteps", "", fmt.Sprintf("session reached its %d step budget", limitValue(l.Session.MaxSteps)))
	}
	if !allowed(u.Turn.Steps+delta.Steps, l.Turn.MaxSteps) {
		return p.stop("turn", "maxSteps", "", fmt.Sprintf("invocation reached %d steps, max is %d", u.Turn.Steps+delta.Steps, limitValue(l.Turn.MaxSteps)))
	}
	if !allowed(u.Session.OutputTokens+delta.OutputTokens, l.Session.MaxOutputTokens) {
		return p.stop("session", "maxOutputTokens", "", fmt.Sprintf("session output exceeds %d tokens", limitValue(l.Session.MaxOutputTokens)))
	}
	if !allowed(u.Turn.OutputTokens+delta.OutputTokens, l.Turn.MaxOutputTokens) {
		return p.stop("turn", "maxOutputTokens", "", fmt.Sprintf("turn output exceeds %d tokens", limitValue(l.Turn.MaxOutputTokens)))
	}
	// Pending tool calls are counted here, before they run: ResponseUsage
	// counts completed response pairs, so it cannot measure a request.
	if pending := callCount(resp); pending > 0 && !allowed(u.Session.Calls+pending, l.Session.MaxToolCalls) {
		return p.stop("session", "maxToolCalls", "", fmt.Sprintf("session reached its %d tool call/response pair budget", limitValue(l.Session.MaxToolCalls)))
	}
	return allowVerdict()
}

// CheckParallelCalls checks how many tool calls one model response may request
// (the step scope). It returns the number of calls to keep when trimming.
func (p *Policy) CheckParallelCalls(n int) Verdict {
	max := p.limits.limits.Step.MaxToolCalls
	if allowed(n, max) {
		return Verdict{Kind: Allow, Keep: -1, Remaining: -1}
	}
	keep := limitValue(max)
	if keep < 0 {
		keep = 0
	}
	v := p.deny("step", "maxToolCalls", "", fmt.Sprintf("response requested %d tool calls, max is %d; kept %d, %d dropped", n, limitValue(max), keep, n-keep))
	v.Kind = Trim
	v.Keep = keep
	v.KeepUnit = "calls"
	v.Remaining = n - keep
	v.Offset = keep
	return v
}

// CheckToolCall checks the tool scope for one call before it runs: batch size,
// per-tool and per-turn call counts, plus the permission plan for every batch
// element. It returns a verdict plus an optional plan the caller applies.
func (p *Policy) CheckToolCall(tool string, args map[string]any, u Usage) (Verdict, *BatchPlan) {
	if verdict := p.CheckToolLimits(tool, batchLen(args), u); verdict.Kind != Allow {
		return verdict, nil
	}
	return p.planBatch(tool, args)
}

func batchLen(args map[string]any) int {
	reqs, ok := args["requests"].([]any)
	if !ok {
		return 0
	}
	return len(reqs)
}

// CheckToolLimits checks the tool scope for one call before it runs: batch size
// and per-tool/per-turn call counts. Every batch element's resource is
// authorized separately by the permission checks.
//
// The call counts are of completed call/response pairs in the account, so they
// lag a parallel burst: N calls requested by one model response all see the
// same snapshot and can overshoot a per-tool cap by up to N-1. step.maxToolCalls
// is what bounds a parallel burst; the per-tool cap is enforced from the next
// response onward.
func (p *Policy) CheckToolLimits(tool string, n int, u Usage) Verdict {
	limits := p.toolLimits(tool)
	if !allowed(n, limits.MaxBatchSize) {
		return p.deny("tools", "maxBatchSize", tool, fmt.Sprintf("%s received %d requests, max is %d", tool, n, limitValue(limits.MaxBatchSize)))
	}
	// The call about to run will complete one more pair.
	if !allowed(u.Turn.ToolCalls[tool]+1, limits.MaxToolCalls) {
		return p.deny("tools", "maxToolCalls", tool, fmt.Sprintf("%s call %d exceeds the %d per-tool limit", tool, u.Turn.ToolCalls[tool]+1, limitValue(limits.MaxToolCalls)))
	}
	// The turn limit is on all tool calls in the turn, not just this tool's.
	if !allowed(u.Turn.Calls+1, p.limits.limits.Turn.MaxToolCalls) {
		return p.deny("turn", "maxToolCalls", tool, fmt.Sprintf("%s call/response pair %d exceeds the %d per-turn limit", tool, u.Turn.Calls+1, limitValue(p.limits.limits.Turn.MaxToolCalls)))
	}
	return allowVerdict()
}

// CheckToolResult checks one tool result (a call or a single batch element)
// against the tool-scope output limit and reports the trim. It never mutates
// the result; the caller applies the trim with TrimUnits.
//
// Two limits can bite here: the token cap (maxOutputTokens) and, when the
// inherited trim spec says so, a line count. When both are armed the line trim
// wins: lines are the unit the configured trim names, and it is the more
// aggressive cut. The paging fields are in whatever unit KeepUnit names.
func (p *Policy) CheckToolResult(ctx context.Context, tool, out string) Verdict {
	max := p.toolLimits(tool).MaxOutputTokens
	tokenOver := false
	keptTokens, original := 0, 0
	if p.truncator != nil && max != nil && *max >= 0 {
		_, count, total, err := p.truncator.Truncate(ctx, out, *max)
		if err == nil && total > count {
			tokenOver, keptTokens, original = true, count, total
		}
	}
	lines := len(strings.Split(strings.TrimSuffix(out, "\n"), "\n"))
	lineSpec, hasLines := p.TrimSpec("tools")
	lineOver := hasLines && lineSpec.Unit == "lines" && lines > lineSpec.First
	if !tokenOver && !lineOver {
		return allowVerdict()
	}
	if lineOver {
		v := p.deny("tools", "maxOutputTokens", tool, fmt.Sprintf("%s tool result kept %d of %d lines, %d lines remaining", tool, lineSpec.First, lines, lines-lineSpec.First))
		v.Kind = Trim
		v.Keep = lineSpec.First
		v.KeepUnit = "lines"
		v.Offset = lineSpec.First
		v.Remaining = lines - lineSpec.First
		return v
	}
	v := p.deny("tools", "maxOutputTokens", tool, fmt.Sprintf("%s tool result kept %d of %d tokens, %d tokens remaining", tool, keptTokens, original, original-keptTokens))
	v.Kind = Trim
	v.Keep = keptTokens
	v.KeepUnit = "tokens"
	v.Offset = keptTokens
	v.Remaining = original - keptTokens
	return v
}

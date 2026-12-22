package policy

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/adk/v2/model"

	"github.com/verdverm/veg/pkg/agent/config"
)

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
func (p *Policy) toolLimits(tool string) config.LimitSet {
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

// CheckBatch reports whether a batch of n elements is permitted. It is the
// handler-side recheck of the same tool-scope limits the BeforeTool callback
// already applied (defense in depth for handlers invoked without the
// callback). Callers that need a Go error wrap it themselves.
func (p *Policy) CheckBatch(tool string, n int) Verdict {
	return p.CheckToolLimits(tool, n, Usage{})
}

// BatchSize reports how many of n batch elements may run under the tool scope.
// It is the derived count from the same check: n when unlimited, otherwise the
// resolved cap. Kept on the verdict's Keep for any caller that wants it from
// the check itself.
func (p *Policy) BatchSize(tool string, n int) int {
	max := limitValue(p.toolLimits(tool).MaxBatchSize)
	if max < 0 || n < max {
		return n
	}
	return max
}

func (p *Policy) batchDetail(tool string, n, max int) string {
	return fmt.Sprintf("%s received %d requests, max is %d", tool, n, max)
}

// OutputResult is kept only for any straggler references; the payload lives
// on Verdict.
type OutputResult = Verdict

// OutputTokens is the one output-size check: it bounds `text` to the output
// limit of the given scope ("tools" resolves the tool's selector, "step" is
// the model response part cap), applying any configured trim spec. The verdict
// carries the kept prefix in Text, the retained token count in Keep, and the
// discarded token count in Remaining.
func (p *Policy) OutputTokens(ctx context.Context, scope, tool, text string) Verdict {
	var max *int
	if scope == "step" {
		max = p.limits.limits.Step.MaxOutputTokens
		tool = "model"
		return p.truncate(ctx, "step", tool, text, max, "step")
	}
	// tools scope: maxOutputTokens cap and trim spec, more aggressive wins.
	limits := p.toolLimits(tool)
	keptTokens, original := -1, 0
	capApplied, trimApplied := "", ""
	max = limits.MaxOutputTokens
	if p.truncator != nil && max != nil && *max >= 0 {
		_, count, total, err := p.truncator.Truncate(ctx, text, *max)
		if err == nil && total > count {
			keptTokens, original = count, total
			capApplied = fmt.Sprintf("maxOutputTokens=%d", *max)
		}
	}
	if spec, ok := p.TrimSpec("tools"); ok && p.truncator != nil {
		_, count, total, err := p.truncator.Truncate(ctx, text, spec.First)
		if err == nil && total > count {
			if keptTokens < 0 || count < keptTokens {
				keptTokens, original = count, total
				capApplied, trimApplied = "", fmt.Sprintf("trim.first=%d", spec.First)
			} else {
				trimApplied = fmt.Sprintf("trim.first=%d", spec.First)
			}
		}
	}
	if keptTokens < 0 {
		return allowVerdict()
	}
	var applied []string
	for _, a := range []string{capApplied, trimApplied} {
		if a != "" {
			applied = append(applied, a)
		}
	}
	v := p.deny("tools", "maxOutputTokens", tool, "")
	v.Kind = Trim
	v.Keep = keptTokens
	v.Offset = keptTokens
	v.Remaining = original - keptTokens
	v.Detail = fmt.Sprintf("%s tool result kept %d of %d tokens, %d tokens remaining (%s)", tool, v.Keep, original, v.Remaining, strings.Join(applied, ", "))
	v.Notice = p.notice("tools", "maxOutputTokens", tool, v.Detail)
	if kept, _, _, err := p.truncator.Truncate(ctx, text, keptTokens); err == nil {
		v.Text = kept
	}
	return v
}

// truncate is the shared output-size check: it applies the tool's
// maxOutputTokens cap and reports the trim on a Verdict. scope names the
// limit scope and kind the role of the text in the notice ("tool" or "step").
func (p *Policy) truncate(ctx context.Context, scope, tool, output string, max *int, kind string) Verdict {
	if p.truncator == nil || max == nil || *max < 0 {
		return allowVerdict()
	}
	kept, count, original, err := p.truncator.Truncate(ctx, output, *max)
	if err != nil {
		return allowVerdict()
	}
	if original <= count {
		return allowVerdict()
	}
	detail := fmt.Sprintf("%s %s output kept %d of %d tokens, max is %d, %d discarded", tool, kind, count, original, *max, original-count)
	v := p.deny(scope, "maxOutputTokens", tool, detail)
	v.Kind = Trim
	v.Keep = count
	v.Offset = count
	v.Remaining = original - count
	v.Text = kept
	return v
}


// CountTokens measures text in tokens. It returns 0 when no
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
		return p.stop("session", "maxSteps", "", fmt.Sprintf("session already used %d steps, max is %d (checked at invocation admission)", u.Session.Steps, limitValue(l.Session.MaxSteps)))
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

// CheckModelResponse checks a complete model response given the usage
// committed so far: session and turn admission first, then the step scope
// (how many tool calls one response may request). A response that requests
// too many calls is not refused — it is trimmed — so this check can return
// Kind == Trim with the number to keep. The AfterModel hook applies that
// instead of running the model's response forward.
func (p *Policy) CheckModelResponse(resp *model.LLMResponse, u Usage) Verdict {
	if resp == nil || resp.Partial {
		return allowVerdict()
	}
	l := p.limits.limits
	delta := ResponseUsage(resp)
	if !allowed(u.Session.Steps+delta.Steps, l.Session.MaxSteps) {
		return p.stop("session", "maxSteps", "", fmt.Sprintf("session steps would reach %d, max is %d (checked at model response admission)", u.Session.Steps+delta.Steps, limitValue(l.Session.MaxSteps)))
	}
	if !allowed(u.Turn.Steps+delta.Steps, l.Turn.MaxSteps) {
		return p.stop("turn", "maxSteps", "", fmt.Sprintf("invocation reached %d steps, max is %d", u.Turn.Steps+delta.Steps, limitValue(l.Turn.MaxSteps)))
	}
	if !allowed(u.Session.OutputTokens+delta.OutputTokens, l.Session.MaxOutputTokens) {
		return p.stop("session", "maxOutputTokens", "", fmt.Sprintf("session output would reach %d tokens, max is %d (step added %d)", u.Session.OutputTokens+delta.OutputTokens, limitValue(l.Session.MaxOutputTokens), delta.OutputTokens))
	}
	if !allowed(u.Turn.OutputTokens+delta.OutputTokens, l.Turn.MaxOutputTokens) {
		return p.stop("turn", "maxOutputTokens", "", fmt.Sprintf("turn output would reach %d tokens, max is %d (step added %d)", u.Turn.OutputTokens+delta.OutputTokens, limitValue(l.Turn.MaxOutputTokens), delta.OutputTokens))
	}
	// Pending tool calls are counted here, before they run: ResponseUsage
	// counts completed response pairs, so it cannot measure a request.
	if pending := callCount(resp); pending > 0 && !allowed(u.Session.Calls+pending, l.Session.MaxToolCalls) {
		return p.stop("session", "maxToolCalls", "", fmt.Sprintf("session has %d completed tool call/response pairs plus %d pending, max is %d", u.Session.Calls, pending, limitValue(l.Session.MaxToolCalls)))
	}
	if v := p.checkParallelCalls(callCount(resp)); v.Kind == Trim {
		return v
	}
	return allowVerdict()
}

// checkParallelCalls is the step-scope row of the response check: how many
// tool calls one response may request. Too many is a Trim, not a refusal.
func (p *Policy) checkParallelCalls(n int) Verdict {
	max := p.limits.limits.Step.MaxToolCalls
	if allowed(n, max) {
		return Verdict{Kind: Allow, Keep: -1, Remaining: -1}
	}
	keep := limitValue(max)
	if keep < 0 {
		keep = 0
	}
	v := p.deny("step", "maxToolCalls", "", "")
	v.Kind = Trim
	v.Keep = keep
	v.Remaining = n - keep
	v.Offset = keep
	v.Detail = fmt.Sprintf("response requested %d tool calls, max is %d; kept %d, %d dropped", n, limitValue(max), v.Keep, v.Remaining)
	v.Notice = p.notice("step", "maxToolCalls", "", v.Detail)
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
		return p.deny("tools", "maxBatchSize", tool, p.batchDetail(tool, n, limitValue(limits.MaxBatchSize)))
	}
	// The call about to run will complete one more pair.
	if !allowed(u.Turn.ToolCalls[tool]+1, limits.MaxToolCalls) {
		return p.deny("tools", "maxToolCalls", tool, fmt.Sprintf("%s call %d exceeds the %d per-tool limit (%d completed in this turn)", tool, u.Turn.ToolCalls[tool]+1, limitValue(limits.MaxToolCalls), u.Turn.ToolCalls[tool]))
	}
	// The turn limit is on all tool calls in the turn, not just this tool's.
	if !allowed(u.Turn.Calls+1, p.limits.limits.Turn.MaxToolCalls) {
		return p.deny("turn", "maxToolCalls", tool, fmt.Sprintf("%s call/response pair %d exceeds the %d per-turn limit (%d completed pairs across all tools)", tool, u.Turn.Calls+1, limitValue(p.limits.limits.Turn.MaxToolCalls), u.Turn.Calls))
	}
	return allowVerdict()
}

// CheckToolResult checks one tool result (a call or a single batch element)
// against the tool-scope output limit and reports the trim. It never mutates
// the result; the caller applies the trim with TrimTokens, or reads the kept
// prefix from the verdict's Text.
func (p *Policy) CheckToolResult(ctx context.Context, tool, out string) Verdict {
	return p.OutputTokens(ctx, "tools", tool, out)
}

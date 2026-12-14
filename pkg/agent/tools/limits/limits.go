// Package limits enforces per-agent work and context budgets.
package limits

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/models"
)

const defaultGuidance = "Reply with a more targeted request: narrow glob/grep patterns, name specific paths, batch at most maxBatchSize items, and read line ranges (startLine/endLine) instead of whole files."

// Truncator is implemented by both local and provider-backed tokenizers.
type Truncator = models.Truncator

type Policy struct {
	config config.Limits
	tokens Truncator
}

func Compile(l config.Limits, tokens Truncator) (*Policy, error) {
	if err := config.ValidateLimits(l); err != nil {
		return nil, err
	}
	return &Policy{config: l, tokens: tokens}, nil
}

func (p *Policy) notice(limit, detail string) string {
	msg := fmt.Sprintf("limit exceeded (%s): %s. %s", limit, detail, defaultGuidance)
	if strings.TrimSpace(p.config.Guidance) != "" {
		msg += " " + strings.TrimSpace(p.config.Guidance)
	}
	return msg
}

func allowed(n int, max *int) bool { return max == nil || *max == 0 || n <= *max }

func (p *Policy) toolLimits(tool string) config.UnitLimits {
	out := p.config.Tools.Limits
	for _, selector := range config.OrderedToolSelectors(tool, p.config.Tools.Rules) {
		rule := p.config.Tools.Rules[selector].Limits
		if rule.MaxOutputTokens != nil {
			out.MaxOutputTokens = rule.MaxOutputTokens
		}
		if rule.MaxBatchSize != nil {
			out.MaxBatchSize = rule.MaxBatchSize
		}
		if rule.MaxToolCalls != nil {
			out.MaxToolCalls = rule.MaxToolCalls
		}
	}
	return out
}

func (p *Policy) CheckBatch(ctx agent.Context, tool string, n int) error {
	max := p.toolLimits(tool).MaxBatchSize
	if !allowed(n, max) {
		return fmt.Errorf("%s", p.notice("maxBatchSize", fmt.Sprintf("%s received %d requests, max is %d", tool, n, *max)))
	}
	return nil
}

// OutputResult retains the token-bounded prefix and describes what was removed.
type OutputResult struct {
	Content  string
	Notice   string
	Original int
	Kept     int
}

func (p *Policy) LimitItemOutput(ctx agent.Context, tool, output string) OutputResult {
	max := p.toolLimits(tool).MaxOutputTokens
	return p.truncate(ctx, tool, output, max, "tool")
}

func (p *Policy) truncate(ctx context.Context, scope, output string, max *int, kind string) OutputResult {
	if p.tokens == nil || max == nil || *max <= 0 {
		return OutputResult{Content: output}
	}
	kept, count, original, err := p.tokens.Truncate(ctx, output, *max)
	if err != nil {
		// Tokenizer failures must not discard successful tool work. Fall back to
		// unmodified output; the next aggregate guard can still bound the result.
		return OutputResult{Content: output}
	}
	result := OutputResult{Content: kept, Original: original, Kept: count}
	if original > count {
		result.Notice = p.notice("maxOutputTokens", fmt.Sprintf("%s %s output was truncated from %d to %d of %d tokens", scope, kind, count, *max, original))
	}
	return result
}

// Invocation state is keyed by ADK invocation ID and stores its immutable
// per-agent policy. Tools resolve through this registry instead of global config.
type invocationState struct {
	policy       *Policy
	mu           sync.Mutex
	lastAt       time.Time
	outputTokens int
	toolCalls    map[string]int
	steps        int
}

var registry = struct {
	sync.Mutex
	invocations map[string]*invocationState
}{invocations: make(map[string]*invocationState)}

const maxTrackedInvocations = 128

func stateFor(id string, policy *Policy) *invocationState {
	registry.Lock()
	defer registry.Unlock()
	s := registry.invocations[id]
	if s == nil {
		if len(registry.invocations) >= maxTrackedInvocations {
			ids := make([]string, 0, len(registry.invocations))
			for id := range registry.invocations {
				ids = append(ids, id)
			}
			sort.Slice(ids, func(i, j int) bool {
				return registry.invocations[ids[i]].lastAt.Before(registry.invocations[ids[j]].lastAt)
			})
			for _, id := range ids[:len(ids)/2] {
				delete(registry.invocations, id)
			}
		}
		s = &invocationState{policy: policy, toolCalls: make(map[string]int)}
		registry.invocations[id] = s
	}
	s.lastAt = time.Now()
	return s
}

func policyFor(ctx agent.Context) *Policy {
	registry.Lock()
	s := registry.invocations[ctx.InvocationID()]
	registry.Unlock()
	if s != nil {
		return s.policy
	}
	return stateFor(ctx.InvocationID(), defaultPolicy).policy
}

var defaultPolicy, _ = Compile(config.DefaultLimits(), nil)

func PolicyFor(ctx agent.Context) *Policy { return policyFor(ctx) }

func CheckBatch(ctx agent.Context, tool string, n int) error {
	return policyFor(ctx).CheckBatch(ctx, tool, n)
}

func LimitItemOutput(ctx agent.Context, tool, output string) OutputResult {
	return policyFor(ctx).LimitItemOutput(ctx, tool, output)
}

func (p *Policy) BatchSize(ctx agent.Context, tool string) int {
	max := p.toolLimits(tool).MaxBatchSize
	if max == nil || *max == 0 {
		return 0
	}
	return *max
}

func (p *Policy) GuardBatchArgs(ctx agent.Context, tool string, args map[string]any) map[string]any {
	reqs, ok := args["requests"].([]any)
	if !ok {
		return nil
	}
	if err := p.CheckBatch(ctx, tool, len(reqs)); err != nil {
		return map[string]any{"status": "error", "error": err.Error()}
	}
	return nil
}

func (p *Policy) BeginInvocation(ctx agent.Context) {
	stateFor(ctx.InvocationID(), p)
}

// GuardToolCall reserves a call/response pair before executing side effects.
func (p *Policy) GuardToolCall(ctx agent.Context, tool string) map[string]any {
	s := stateFor(ctx.InvocationID(), p)
	s.mu.Lock()
	defer s.mu.Unlock()
	max := p.toolLimits(tool).MaxToolCalls
	s.toolCalls[tool]++
	if !allowed(s.toolCalls[tool], max) {
		return map[string]any{"status": "error", "error": p.notice("maxToolCalls", fmt.Sprintf("%s call/response pair %d exceeds the %d per-turn limit", tool, s.toolCalls[tool], *max))}
	}
	return nil
}

func (p *Policy) GuardToolResult(ctx agent.Context, tool string, result map[string]any) map[string]any {
	if result == nil {
		return nil
	}
	s := stateFor(ctx.InvocationID(), p)
	s.mu.Lock()
	defer s.mu.Unlock()
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil
	}
	limited := p.truncate(ctx, tool, string(encoded), p.config.Session.Event.MaxOutputTokens, "event")
	turnLimit := p.remainingLimit(p.config.Session.Turn.MaxOutputTokens, s.outputTokens)
	if next := p.truncate(ctx, tool, limited.Content, turnLimit, "turn aggregate"); next.Notice != "" {
		limited = next
	}
	sessionLimit := p.remainingLimit(p.config.Session.Limits.MaxOutputTokens, p.sessionUsage(ctx).outputTokens)
	if next := p.truncate(ctx, tool, limited.Content, sessionLimit, "session aggregate"); next.Notice != "" {
		limited = next
	}
	s.outputTokens += limited.Kept
	if limited.Notice == "" {
		return nil
	}
	return map[string]any{
		"status": "truncated", "content": limited.Content, "truncated": true,
		"originalTokens": limited.Original, "returnedTokens": limited.Kept, "note": limited.Notice,
	}
}

func (p *Policy) ChargeResult(ctx agent.Context, tool string, result map[string]any) bool {
	return p.GuardToolResult(ctx, tool, result) == nil
}

func (p *Policy) remainingLimit(max *int, used int) *int {
	if max == nil || *max == 0 {
		return max
	}
	remaining := *max - used
	if remaining < 0 {
		remaining = 0
	}
	return &remaining
}

type usage struct {
	turns, steps, calls, outputTokens int
}

func (p *Policy) sessionUsage(ctx agent.Context) usage {
	var out usage
	if p.config.Session.Limits.MaxOutputTokens != nil && *p.config.Session.Limits.MaxOutputTokens > 0 {
		seenTurns := make(map[string]struct{})
		for event := range ctx.Session().Events().All() {
			if event == nil || event.Partial {
				continue
			}
			if event.Content != nil && event.Content.Role == genai.RoleUser && event.Author == "user" && len(contentParts(event.Content)) > 0 {
				if _, ok := seenTurns[event.InvocationID]; !ok {
					out.turns++
					seenTurns[event.InvocationID] = struct{}{}
				}
			}
			for _, part := range contentParts(event.Content) {
				out.steps++
				if part.FunctionResponse != nil {
					out.calls++
					if encoded, err := json.Marshal(part.FunctionResponse.Response); err == nil && p.tokens != nil {
						count, err := p.tokens.CountTokens(ctx, string(encoded))
						if err == nil {
							out.outputTokens += count
						}
					}
				}
			}
		}
	}
	return out
}

func (p *Policy) GuardModelResponse(ctx agent.Context, resp *model.LLMResponse) *model.LLMResponse {
	if resp == nil || resp.Partial {
		return nil
	}
	s := stateFor(ctx.InvocationID(), p)
	s.mu.Lock()
	defer s.mu.Unlock()
	parts := contentParts(resp.Content)
	sessionUsage := p.sessionUsage(ctx)
	if !allowed(sessionUsage.steps+len(parts), p.config.Session.Limits.MaxSteps) {
		ctx.EndInvocation()
		return &model.LLMResponse{Content: genai.NewContentFromText(p.notice("maxSteps", fmt.Sprintf("session reached its %d step budget", *p.config.Session.Limits.MaxSteps)), genai.RoleModel)}
	}
	s.steps += len(parts)
	maxSteps := p.config.Session.Turn.MaxSteps
	if !allowed(s.steps, maxSteps) {
		ctx.EndInvocation()
		return &model.LLMResponse{Content: genai.NewContentFromText(p.notice("maxSteps", fmt.Sprintf("invocation reached %d parts, max is %d", s.steps, *maxSteps)), genai.RoleModel)}
	}
	maxCalls := p.config.Session.Event.MaxToolCalls
	// session.turn limits are enforced by the invocation-wide per-tool counter.
	calls := 0
	for _, part := range parts {
		if part.FunctionCall != nil {
			calls++
		}
	}
	if allowed(calls, maxCalls) {
		return p.limitEventOutput(ctx, resp)
	}
	kept := make([]*genai.Part, 0, len(parts))
	seen, dropped := 0, 0
	for _, part := range parts {
		if part.FunctionCall != nil {
			seen++
			if seen > *maxCalls {
				dropped++
				continue
			}
		}
		kept = append(kept, part)
	}
	kept = append(kept, &genai.Part{Text: p.notice("maxToolCalls", fmt.Sprintf("%d tool calls requested, max is %d; the last %d were dropped and did not run", calls, *maxCalls, dropped))})
	limited := *resp
	if resp.Content != nil {
		content := *resp.Content
		content.Parts = kept
		limited.Content = &content
	}
	if outputLimited := p.limitEventOutput(ctx, &limited); outputLimited != nil {
		return outputLimited
	}
	return &limited
}

func (p *Policy) limitEventOutput(ctx agent.Context, resp *model.LLMResponse) *model.LLMResponse {
	if p.config.Session.Event.MaxOutputTokens == nil || *p.config.Session.Event.MaxOutputTokens == 0 || resp.Content == nil {
		return nil
	}
	changed := false
	content := *resp.Content
	content.Parts = make([]*genai.Part, 0, len(resp.Content.Parts))
	for _, part := range resp.Content.Parts {
		copy := *part
		if part.Text != "" {
			limited := p.truncate(ctx, "model", part.Text, p.config.Session.Event.MaxOutputTokens, "event")
			if limited.Notice != "" {
				copy.Text = limited.Content + "\n" + limited.Notice
				changed = true
			}
		}
		if part.FunctionCall != nil {
			if args, ok := p.limitJSON(ctx, part.FunctionCall.Args, p.config.Session.Event.MaxOutputTokens); ok {
				copy.FunctionCall = &genai.FunctionCall{ID: part.FunctionCall.ID, Name: part.FunctionCall.Name, Args: args}
				changed = true
			}
		}
		content.Parts = append(content.Parts, &copy)
	}
	if !changed {
		return nil
	}
	limited := *resp
	limited.Content = &content
	return &limited
}

func (p *Policy) limitJSON(ctx agent.Context, value any, max *int) (map[string]any, bool) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, false
	}
	limited := p.truncate(ctx, "tool call", string(encoded), max, "event")
	if limited.Notice == "" {
		return nil, false
	}
	return map[string]any{"content": limited.Content, "truncated": true, "originalTokens": limited.Original, "returnedTokens": limited.Kept, "note": limited.Notice}, true
}

// CheckSession derives counts from durable events, so clone/splice operations
// cannot leave stale aggregate counters behind.
func (p *Policy) CheckSession(ctx agent.Context) error {
	usage := p.sessionUsage(ctx)
	if !allowed(usage.turns+1, p.config.Session.Limits.MaxTurns) {
		return fmt.Errorf("%s", p.notice("maxTurns", fmt.Sprintf("session already has %d user/assistant turns, max is %d", usage.turns, *p.config.Session.Limits.MaxTurns)))
	}
	if !allowed(usage.calls+1, p.config.Session.Limits.MaxToolCalls) {
		return fmt.Errorf("%s", p.notice("maxToolCalls", fmt.Sprintf("session already has %d tool call/response pairs, max is %d", usage.calls, *p.config.Session.Limits.MaxToolCalls)))
	}
	return nil
}

func contentParts(content *genai.Content) []*genai.Part {
	if content == nil {
		return nil
	}
	return content.Parts
}

package limits

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/models"
)

const defaultGuidance = "Reply with a more targeted request: narrow glob/grep patterns, name specific paths, batch at most maxBatchSize items, and read line ranges (startLine/endLine) instead of whole files."

// Truncator is implemented by both local and provider-backed tokenizers.
type Truncator = models.Truncator

type selector struct {
	name     string
	limits   config.UnitLimits
	guidance config.UnitGuidance
}

func (s *selector) matches(tool string) bool {
	switch s.name {
	case "*":
		return true
	case "fs_*":
		return strings.HasPrefix(tool, "fs_")
	case "fs_ro":
		switch tool {
		case "fs_read", "fs_list", "fs_glob", "fs_grep":
			return true
		}
	case "fs_rw":
		switch tool {
		case "fs_write", "fs_edit", "fs_del":
			return true
		}
	}
	return s.name == tool
}

type Policy struct {
	config    config.Limits
	guidance  config.Guidance
	tokens    Truncator
	sessions  SessionFetcher
	selectors map[string]*selector

	mu               sync.Mutex
	invocationID     string
	toolCalls        int
	toolOutputTokens int
}

// SessionFetcher resolves the session for limit accounting. ADK's callback and
// tool context wrappers deliberately return nil from Session(), so the policy
// asks the session service instead, the same way project-context injection
// does. A nil fetcher falls back to the context's own Session().
type SessionFetcher func(ctx agent.Context) session.Session

// SessionServiceFetcher builds a SessionFetcher over a session service. Fetch
// failures degrade to "no session", so a limit check never fails a tool call.
func SessionServiceFetcher(svc session.Service) SessionFetcher {
	if svc == nil {
		return nil
	}
	return func(ctx agent.Context) session.Session {
		resp, err := svc.Get(ctx, &session.GetRequest{
			AppName:   ctx.AppName(),
			UserID:    ctx.UserID(),
			SessionID: ctx.SessionID(),
		})
		if err != nil || resp == nil {
			return nil
		}
		return resp.Session
	}
}

func Compile(l config.Limits, guidance config.Guidance, tokens Truncator, sessions SessionFetcher) (*Policy, error) {
	if err := config.ValidateLimits(l); err != nil {
		return nil, err
	}
	if err := config.ValidateGuidance(guidance); err != nil {
		return nil, err
	}
	p := &Policy{config: l, guidance: guidance, tokens: tokens, sessions: sessions, selectors: make(map[string]*selector)}
	names := make(map[string]struct{}, len(l.Tools.Rules)+len(guidance.Tools.Rules))
	for name := range l.Tools.Rules {
		names[name] = struct{}{}
	}
	for name := range guidance.Tools.Rules {
		names[name] = struct{}{}
	}
	for name := range names {
		p.selectors[name] = &selector{name: name, limits: l.Tools.Rules[name].Limits, guidance: guidance.Tools.Rules[name].Guidance}
	}
	return p, nil
}

func (p *Policy) customGuidance(scope, limit, tool string) string {
	if p == nil {
		return ""
	}
	var out string
	if tool != "" {
		out = unitGuidance(p.guidance.Tools.Guidance, limit)
		for _, name := range config.OrderedToolSelectors(tool, p.selectors) {
			if custom := unitGuidance(p.selectors[name].guidance, limit); custom != "" {
				out = custom
			}
		}
	}
	switch scope {
	case "session":
		if limit == "maxTurns" {
			return p.guidance.Session.Limits.MaxTurns
		}
		if limit == "maxSteps" {
			return p.guidance.Session.Limits.MaxSteps
		}
		if custom := unitGuidance(p.guidance.Session.Limits.UnitGuidance, limit); custom != "" {
			out = custom
		}
	case "turn":
		if limit == "maxSteps" {
			return p.guidance.Session.Turn.MaxSteps
		}
		if custom := unitGuidance(p.guidance.Session.Turn.UnitGuidance, limit); custom != "" {
			out = custom
		}
	case "event":
		if custom := unitGuidance(p.guidance.Session.Event, limit); custom != "" {
			out = custom
		}
	}
	return out
}

func unitGuidance(g config.UnitGuidance, limit string) string {
	switch limit {
	case "maxOutputTokens":
		return g.MaxOutputTokens
	case "maxBatchSize":
		return g.MaxBatchSize
	case "maxToolCalls":
		return g.MaxToolCalls
	default:
		return ""
	}
}

func (p *Policy) notice(scope, limit, tool, detail string) string {
	msg := fmt.Sprintf("limit exceeded (%s): %s. %s", limit, detail, defaultGuidance)
	if custom := strings.TrimSpace(p.customGuidance(scope, limit, tool)); custom != "" {
		msg += " " + custom
	}
	return msg
}

func allowed(n int, max *int) bool { return max == nil || *max < 0 || n <= *max }

func (p *Policy) toolLimits(tool string) config.UnitLimits {
	out := p.config.Tools.Limits
	for _, name := range config.OrderedToolSelectors(tool, p.selectors) {
		rule := p.selectors[name].limits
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

func (p *Policy) BatchSize(tool string, n int) int {
	if p == nil {
		return n
	}
	limits := []config.UnitLimits{p.config.Session.Limits.UnitLimits, p.config.Session.Turn.UnitLimits, p.config.Session.Event, p.toolLimits(tool)}
	max := -1
	for _, unit := range limits {
		if unit.MaxBatchSize != nil && *unit.MaxBatchSize >= 0 && (max < 0 || *unit.MaxBatchSize < max) {
			max = *unit.MaxBatchSize
		}
	}
	if max < 0 || n < max {
		return n
	}
	return max
}

func (p *Policy) CheckBatch(tool string, n int) error {
	if p == nil {
		return nil
	}
	if p.BatchSize(tool, n) < n {
		return fmt.Errorf("%s", p.notice("event", "maxBatchSize", tool, fmt.Sprintf("%s received %d requests, max is %d", tool, n, p.BatchSize(tool, n))))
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
	if p == nil {
		return OutputResult{Content: output}
	}
	max := p.toolLimits(tool).MaxOutputTokens
	return p.truncate(ctx, "tool", tool, output, max, "tool")
}

func (p *Policy) truncate(ctx context.Context, scope, tool, output string, max *int, kind string) OutputResult {
	if p == nil || p.tokens == nil || max == nil || *max < 0 {
		return OutputResult{Content: output}
	}
	kept, count, original, err := p.tokens.Truncate(ctx, output, *max)
	if err != nil {
		return OutputResult{Content: output}
	}
	result := OutputResult{Content: kept, Original: original, Kept: count}
	if original > count {
		result.Notice = p.notice(scope, "maxOutputTokens", tool, fmt.Sprintf("%s %s output kept %d of %d tokens", tool, kind, count, original))
	}
	return result
}

func (p *Policy) GuardBatchArgs(tool string, args map[string]any) map[string]any {
	reqs, ok := args["requests"].([]any)
	if !ok {
		return nil
	}
	if err := p.CheckBatch(tool, len(reqs)); err != nil {
		return map[string]any{"status": "error", "error": err.Error()}
	}
	return nil
}

// GuardToolCall reserves a call/response pair before executing side effects.
func (p *Policy) GuardToolCall(ctx agent.Context, tool string) map[string]any {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.invocationID != ctx.InvocationID() {
		p.invocationID = ctx.InvocationID()
		p.toolCalls = 0
		p.toolOutputTokens = 0
	}
	p.toolCalls++
	turnMax := p.config.Session.Turn.MaxToolCalls
	toolMax := p.toolLimits(tool).MaxToolCalls
	if !allowed(p.toolCalls, turnMax) || !allowed(p.toolCalls, toolMax) {
		max := turnMax
		if toolMax != nil && *toolMax >= 0 && (max == nil || *max < 0 || *toolMax < *max) {
			max = toolMax
		}
		return map[string]any{"status": "error", "error": p.notice("turn", "maxToolCalls", tool, fmt.Sprintf("%s call/response pair %d exceeds the %d per-turn limit", tool, p.toolCalls, *max))}
	}
	return nil
}

func (p *Policy) GuardToolResult(ctx agent.Context, tool string, result map[string]any) map[string]any {
	if p == nil || p.tokens == nil {
		return nil
	}
	p.beginInvocation(ctx.InvocationID())
	if result == nil {
		return nil
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return map[string]any{"status": "error", "error": fmt.Sprintf("while sizing tool result: %v", err)}
	}
	// The usage scan walks the whole session, so it runs before the lock is
	// taken rather than holding the policy mutex across O(history) work.
	remaining := p.config.Session.Turn.MaxOutputTokens
	if remaining != nil && *remaining >= 0 {
		turnUsed := p.sessionUsage(ctx).turn.outputTokens
		p.mu.Lock()
		turnToolUsed := p.toolOutputTokens
		p.mu.Unlock()
		budget := *remaining - turnUsed - turnToolUsed
		if budget < 0 {
			budget = 0
		}
		remaining = &budget
	}
	max := remaining
	scope := "turn"
	if eventMax := p.config.Session.Event.MaxOutputTokens; eventMax != nil && *eventMax >= 0 && (max == nil || *max < 0 || *eventMax < *max) {
		max = eventMax
		scope = "event"
	}
	limited := p.truncate(ctx, scope, tool, string(encoded), max, "tool result")
	if limited.Notice == "" {
		counted, err := p.countTokens(ctx, string(encoded))
		if err != nil {
			return map[string]any{"status": "error", "error": fmt.Sprintf("while counting tool result tokens: %v", err)}
		}
		p.mu.Lock()
		p.toolOutputTokens += counted
		p.mu.Unlock()
		return nil
	}
	// Charge the tokens retained (what the model sees), not the original size,
	// so one oversized result does not consume the rest of the turn budget.
	p.mu.Lock()
	p.toolOutputTokens += limited.Kept
	p.mu.Unlock()
	return map[string]any{"content": limited.Content, "truncated": true, "note": limited.Notice}
}

// countTokens reports the tokens a result would send to the model. A provider
// backed tokenizer (provider "http") is asked to count; if it fails, the local
// codec gives the count instead of failing the tool call.
func (p *Policy) countTokens(ctx context.Context, text string) (int, error) {
	if count, err := p.tokens.CountTokens(ctx, text); err == nil {
		return count, nil
	}
	_, counted, _, err := p.tokens.Truncate(ctx, text, -1)
	return counted, err
}

// usage reads counts and exact provider token metadata; it never tokenizes
// already processed events or tool results.
func (p *Policy) sessionUsage(ctx agent.Context) usage {
	var out usage
	events := p.sessionEvents(ctx)
	if events == nil {
		return out
	}
	seenTurns := make(map[string]struct{})
	for event := range events.All() {
		if event == nil || event.Partial {
			continue
		}
		if event.InvocationID == ctx.InvocationID() && !(event.Author == "user" && event.Content != nil && event.Content.Role == genai.RoleUser) {
			out.turn = p.eventUsage(event, out.turn)
		}
		if event.Content != nil && event.Content.Role == genai.RoleUser && event.Author == "user" {
			for _, part := range event.Content.Parts {
				if part.Text == "" {
					continue
				}
				if _, ok := seenTurns[event.InvocationID]; !ok {
					out.turns++
					seenTurns[event.InvocationID] = struct{}{}
				}
			}
		}
		if !(event.Author == "user" && event.Content != nil && event.Content.Role == genai.RoleUser) {
			out.session = p.eventUsage(event, out.session)
		}
	}
	out.session.steps += out.session.requests
	out.turn.steps += out.turn.requests
	return out
}

// sessionEvents resolves the durable event list for a context. The fetcher is
// preferred because callback and tool contexts hide the session from Session().
func (p *Policy) sessionEvents(ctx agent.Context) session.Events {
	if p.sessions != nil {
		if sess := p.sessions(ctx); sess != nil {
			return sess.Events()
		}
		return nil
	}
	if sess := ctx.Session(); sess != nil {
		return sess.Events()
	}
	return nil
}

type eventUsage struct {
	steps, calls, requests, outputTokens int
}

type usage struct {
	turns         int
	session, turn eventUsage
}

func (p *Policy) eventUsage(event *session.Event, out eventUsage) eventUsage {
	parts := contentParts(event.Content)
	responses := 0
	for _, part := range parts {
		switch {
		case part.FunctionCall != nil:
			out.requests++
		case part.FunctionResponse != nil:
			responses++
			out.steps++
		default:
			out.steps++
		}
	}
	out.calls += responses
	out.requests -= responses
	if out.requests < 0 {
		out.requests = 0
	}
	if event.UsageMetadata != nil {
		out.outputTokens += int(event.UsageMetadata.CandidatesTokenCount + event.UsageMetadata.ThoughtsTokenCount)
	}
	return out
}

func (p *Policy) GuardModelResponse(ctx agent.Context, resp *model.LLMResponse) *model.LLMResponse {
	if p == nil || resp == nil || resp.Partial {
		return nil
	}
	parts := contentParts(resp.Content)
	u := p.sessionUsage(ctx)
	current := p.eventUsage(&session.Event{LLMResponse: *resp}, eventUsage{})
	current.steps += current.requests
	if !allowed(u.session.steps+current.steps, p.config.Session.Limits.MaxSteps) {
		return limitResponse(p.notice("session", "maxSteps", "", fmt.Sprintf("session reached its %d step budget", *p.config.Session.Limits.MaxSteps)))
	}
	if !allowed(u.turn.steps+current.steps, p.config.Session.Turn.MaxSteps) {
		return limitResponse(p.notice("turn", "maxSteps", "", fmt.Sprintf("invocation reached %d steps, max is %d", u.turn.steps+current.steps, *p.config.Session.Turn.MaxSteps)))
	}
	if !allowed(u.session.outputTokens+current.outputTokens, p.config.Session.Limits.MaxOutputTokens) {
		return limitResponse(p.notice("session", "maxOutputTokens", "", fmt.Sprintf("session output exceeds %d tokens", *p.config.Session.Limits.MaxOutputTokens)))
	}
	if !allowed(u.turn.outputTokens+current.outputTokens, p.config.Session.Turn.MaxOutputTokens) {
		return limitResponse(p.notice("turn", "maxOutputTokens", "", fmt.Sprintf("turn output exceeds %d tokens", *p.config.Session.Turn.MaxOutputTokens)))
	}
	if !allowed(u.session.calls+1, p.config.Session.Limits.MaxToolCalls) && current.requests > 0 {
		return limitResponse(p.notice("session", "maxToolCalls", "", fmt.Sprintf("session reached its %d tool call/response pair budget", *p.config.Session.Limits.MaxToolCalls)))
	}

	limited := *resp
	maxCalls := p.config.Session.Event.MaxToolCalls
	kept := make([]*genai.Part, 0, len(parts))
	seen, dropped := 0, 0
	for _, part := range parts {
		copy := *part
		if part.FunctionCall != nil {
			seen++
			if !allowed(seen, maxCalls) || !p.callWithinTurn(u.turn.calls+seen) {
				dropped++
				continue
			}
			if limited := p.truncate(ctx, "event", part.FunctionCall.Name, mustJSON(part.FunctionCall.Args), p.config.Session.Event.MaxOutputTokens, "event"); limited.Notice != "" {
				dropped++
				kept = append(kept, &genai.Part{Text: limited.Notice})
				continue
			}
		} else if part.Text != "" {
			if result := p.truncate(ctx, "event", "model", part.Text, p.config.Session.Event.MaxOutputTokens, "event"); result.Notice != "" {
				copy.Text = result.Content + "\n" + result.Notice
			}
		}
		kept = append(kept, &copy)
	}
	if dropped > 0 {
		kept = append(kept, &genai.Part{Text: p.notice("event", "maxToolCalls", "", fmt.Sprintf("%d tool calls exceeded their limits and did not run", dropped))})
	}
	if resp.Content != nil {
		content := *resp.Content
		content.Parts = kept
		limited.Content = &content
	}
	return &limited
}

func (p *Policy) callWithinTurn(calls int) bool {
	return allowed(calls, p.config.Session.Turn.MaxToolCalls)
}

func limitResponse(text string) *model.LLMResponse {
	return &model.LLMResponse{Content: genai.NewContentFromText(text, genai.RoleModel), TurnComplete: true}
}

func mustJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}

// CheckSession derives counts from durable events, so clone/splice operations
// cannot leave stale aggregate counters behind.
func (p *Policy) CheckSession(ctx agent.Context) error {
	if p == nil {
		return nil
	}
	p.beginInvocation(ctx.InvocationID())
	u := p.sessionUsage(ctx)
	// The runner appends the user message before BeforeAgent runs, so the
	// current turn's user event is already counted in u.turns. Adding one more
	// would reject the first prompt of a session whose maxTurns is 1.
	if !allowed(u.turns, p.config.Session.Limits.MaxTurns) {
		return fmt.Errorf("%s", p.notice("session", "maxTurns", "", fmt.Sprintf("session already has %d user/assistant turns, max is %d", u.turns, *p.config.Session.Limits.MaxTurns)))
	}
	if !allowed(u.session.outputTokens, p.config.Session.Limits.MaxOutputTokens) {
		return fmt.Errorf("%s", p.notice("session", "maxOutputTokens", "", fmt.Sprintf("session already used %d output tokens, max is %d", u.session.outputTokens, *p.config.Session.Limits.MaxOutputTokens)))
	}
	return nil
}

func (p *Policy) beginInvocation(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.invocationID != id {
		p.invocationID = id
		p.toolCalls = 0
		p.toolOutputTokens = 0
	}
}

func contentParts(content *genai.Content) []*genai.Part {
	if content == nil {
		return nil
	}
	return content.Parts
}

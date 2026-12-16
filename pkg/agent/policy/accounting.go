package policy

import (
	"strings"
	"sync"

	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// InjectedContextKey marks an event as veg's own injected project context, not
// model activity or a user turn. Tagged events contribute nothing to usage:
// the model did not request this call, so it must not spend the model's step
// budget or per-tool call quota.
const InjectedContextKey = "veg.injectedContext"

// IsInjectedContextEvent reports whether the event was injected by veg.
//
// The tag is persisted in CustomMetadata as JSON, so the decoded value is
// usually a Go bool but may arrive as the string "true" or a number from a
// different encoder. The check is deliberately tolerant: a silently missed tag
// bills veg's own context reads as model steps and tool calls.
func IsInjectedContextEvent(event *session.Event) bool {
	if event == nil {
		return false
	}
	switch v := event.CustomMetadata[InjectedContextKey].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	case float64:
		return v != 0
	case int:
		return v != 0
	default:
		return false
	}
}

// EventDelta derives the contribution of one persisted event to accounting.
// It is a pure fold: the same event always produces the same delta.
//
// Rules:
//   - partial events contribute nothing
//   - injected project context contributes nothing
//   - a user text event starts a turn and adds no steps or output
//   - a model round trip (a model event carrying text, thinking, or function
//     calls) is one step
//   - a function response completes one call/response pair: Calls++, no step
//   - output tokens come from the provider's UsageMetadata
func EventDelta(event *session.Event) ScopeUsage {
	delta := ScopeUsage{ToolCalls: map[string]int{}}
	if event == nil || event.Partial || IsInjectedContextEvent(event) {
		return delta
	}
	if event.UsageMetadata != nil {
		delta.OutputTokens = int(event.UsageMetadata.CandidatesTokenCount + event.UsageMetadata.ThoughtsTokenCount)
	}
	if event.Content == nil {
		return delta
	}
	// User-role content is the prompt side, never a model round trip.
	isUserTurn := IsUserTextEvent(event)
	modelRoundTrip := false
	for _, part := range event.Content.Parts {
		if part == nil {
			continue
		}
		switch {
		case part.FunctionResponse != nil:
			delta.Calls++
			delta.ToolCalls[part.FunctionResponse.Name]++
		case part.FunctionCall != nil:
			// The call is counted when its response arrives; the response
			// carries the same tool name.
			modelRoundTrip = !isUserTurn
		default:
			modelRoundTrip = !isUserTurn
		}
	}
	if modelRoundTrip {
		delta.Steps = 1
	}
	return delta
}

// IsUserTextEvent reports whether the event is a user-authored text turn.
func IsUserTextEvent(event *session.Event) bool {
	if event == nil || event.Partial || event.Author != "user" || event.Content == nil {
		return false
	}
	if event.Content.Role != genai.RoleUser {
		return false
	}
	for _, part := range event.Content.Parts {
		if part != nil && part.Text != "" {
			return true
		}
	}
	return false
}

func addScope(u ScopeUsage, delta ScopeUsage) ScopeUsage {
	merged := ScopeUsage{
		Turns:        u.Turns + delta.Turns,
		Steps:        u.Steps + delta.Steps,
		Calls:        u.Calls + delta.Calls,
		OutputTokens: u.OutputTokens + delta.OutputTokens,
		ToolCalls:    make(map[string]int, len(u.ToolCalls)+len(delta.ToolCalls)),
	}
	for name, count := range u.ToolCalls {
		merged.ToolCalls[name] = count
	}
	for name, count := range delta.ToolCalls {
		merged.ToolCalls[name] += count
	}
	return merged
}

func cloneScope(u ScopeUsage) ScopeUsage {
	copy := u
	copy.ToolCalls = make(map[string]int, len(u.ToolCalls))
	for name, count := range u.ToolCalls {
		copy.ToolCalls[name] = count
	}
	return copy
}

// FoldState tracks per-fold context that is not itself usage: which
// invocation is current and whether its user-text turn has been counted.
type FoldState struct {
	invocation  string
	turnCounted bool
}

// FoldEvent folds one event into a usage snapshot and returns the result. It
// mutates nothing the caller passed in, only the fold state. Turn-scoped
// counters reset when the event's invocation differs from the current one, and
// a turn is counted once per invocation on the first user text event.
func FoldEvent(u Usage, event *session.Event, state *FoldState) Usage {
	if event == nil || event.Partial || IsInjectedContextEvent(event) {
		return u
	}
	next := Usage{Session: cloneScope(u.Session), Turn: cloneScope(u.Turn)}
	if state != nil && event.InvocationID != "" && event.InvocationID != state.invocation {
		state.invocation = event.InvocationID
		state.turnCounted = false
		next.Turn = ScopeUsage{ToolCalls: map[string]int{}}
	}
	if IsUserTextEvent(event) {
		if state == nil || !state.turnCounted {
			if state != nil {
				state.turnCounted = true
			}
			turnDelta := ScopeUsage{Turns: 1}
			next.Session = addScope(next.Session, turnDelta)
			next.Turn = addScope(next.Turn, turnDelta)
		}
		return next
	}
	delta := EventDelta(event)
	next.Session = addScope(next.Session, delta)
	next.Turn = addScope(next.Turn, delta)
	return next
}

// Account is the owner of usage for one session. It is updated once per
// accepted event and read back as a Usage snapshot. It lives at the session
// boundary, never inside a check.
type Account struct {
	mu    sync.Mutex
	usage Usage
	state FoldState
}

func NewAccount() *Account {
	return &Account{usage: Usage{Session: ScopeUsage{ToolCalls: map[string]int{}}, Turn: ScopeUsage{ToolCalls: map[string]int{}}}}
}

// Rebuild recomputes usage from a full event list. It is used when a session
// is loaded, cloned, or spliced, since those replace the canonical event set.
func (a *Account) Rebuild(events []*session.Event) {
	u := Usage{Session: ScopeUsage{ToolCalls: map[string]int{}}, Turn: ScopeUsage{ToolCalls: map[string]int{}}}
	var state FoldState
	for _, event := range events {
		u = FoldEvent(u, event, &state)
	}
	a.mu.Lock()
	a.usage, a.state = u, state
	a.mu.Unlock()
}

// Observe folds one accepted event into the account.
func (a *Account) Observe(event *session.Event) {
	a.mu.Lock()
	a.usage = FoldEvent(a.usage, event, &a.state)
	a.mu.Unlock()
}

// Snapshot returns the current usage.
func (a *Account) Snapshot() Usage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return Usage{Session: cloneScope(a.usage.Session), Turn: cloneScope(a.usage.Turn)}
}

// Reset clears the account for a fresh session.
func (a *Account) Reset() {
	a.mu.Lock()
	a.usage = Usage{Session: ScopeUsage{ToolCalls: map[string]int{}}, Turn: ScopeUsage{ToolCalls: map[string]int{}}}
	a.state = FoldState{}
	a.mu.Unlock()
}

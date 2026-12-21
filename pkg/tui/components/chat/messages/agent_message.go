package messages

import (
	"fmt"
	"strings"
	"time"

	"google.golang.org/adk/v2/session"

	"github.com/verdverm/veg/pkg/tui/core"
)

// Deps is the presentation state the message renderers read. Every field is a
// value: renderers never call back into the module that owns the data, never
// read a clock, and never mutate anything, so the same Deps and events always
// render the same lines.
type Deps struct {
	Theme            core.Theme
	CurrEnv          string
	Spinner          string
	Processing       bool
	Cost             map[string]string
	ToolProgress     map[string]map[int]string
	ToolVerbosity    ToolVerbosity
	ThoughtVerbosity ThoughtVerbosity
}

// AgentMessageInfo renders the one-line info area above a message: marker, env,
// usage, elapsed time, turn counters, and cost.
func AgentMessageInfo(d Deps, events []*session.Event, index int, complete bool) string {
	evt := events[index]
	t := d.Theme

	elapsed := WorkDuration(events, index)
	marker := IconCheck
	if !complete {
		marker = "\u2026"
		if d.Processing && d.Spinner != "" {
			marker = d.Spinner
		}
	}
	line := []string{t.Ok().Render(marker)}

	if currEnv := MessageEnv(events, index, d.CurrEnv); currEnv != "" {
		line = append(line, t.Accent().Render(IconEnv+" "+TrimEnvRegistry(currEnv)))
	}
	line = append(line, "\u00b7")

	if usage := evt.UsageMetadata; usage != nil {
		cacheRead := usage.CachedContentTokenCount
		rate := 0.0
		if usage.PromptTokenCount > 0 {
			rate = float64(cacheRead) / float64(usage.PromptTokenCount) * 100
		}
		line = append(line,
			t.Dim().Render(fmt.Sprintf("cache %s/%s", FmtTokens(int64(cacheRead)), FmtTokens(int64(usage.PromptTokenCount)))),
			fmt.Sprintf("(%.1f%%)", rate),
			t.Warn().Render(fmt.Sprintf("%s %s", IconDown, FmtTokens(int64(usage.CandidatesTokenCount)))),
		)
	}
	line = append(line, "\u00b7")

	if elapsed > 0 {
		line = append(line, t.Dim().Render(FmtDuration(elapsed)))
	}

	// Cumulative [turns:events] counters as of this message, the same pair the
	// session status area reports for the whole session.
	turns := 0
	for i := 0; i <= index && i < len(events); i++ {
		if IsPromptEvent(events[i]) {
			turns++
		}
	}
	line = append(line, t.Dim().Render(fmt.Sprintf("%d-%d", turns, index+1)))

	line = append(line, "|")
	line = append(line, t.Accent().Render("$"+d.Cost[evt.ID]))

	return strings.Join(line, " ")
}

// MessageEnv returns the environment in effect at index: the most recent
// currEnv state delta up to and including it, falling back to current.
func MessageEnv(events []*session.Event, index int, current string) string {
	currEnv := current
	for i := 0; i <= index && i < len(events); i++ {
		if env, ok := events[i].Actions.StateDelta["currEnv"].(string); ok {
			currEnv = env
		}
	}
	return currEnv
}

// IsPromptEvent reports whether the event is a user chat prompt (text, not a
// state-delta or function-response event).
func IsPromptEvent(evt *session.Event) bool {
	if evt.Author != "user" || evt.Content == nil {
		return false
	}
	hasText := false
	for _, p := range evt.Content.Parts {
		if p == nil {
			continue
		}
		if p.FunctionResponse != nil {
			return false
		}
		if p.Text != "" && !p.Thought {
			hasText = true
		}
	}
	return hasText
}

// WorkDuration is the time the event at index spent working: the gap to the
// previous event of the same invocation, summed over its invocation.
func WorkDuration(events []*session.Event, index int) time.Duration {
	if index < 0 || index >= len(events) {
		return 0
	}
	invocationID := events[index].InvocationID
	var elapsed time.Duration
	for i := 1; i <= index; i++ {
		if events[i].InvocationID == invocationID {
			elapsed += WorkDelta(events, i)
		}
	}
	return elapsed
}

// WorkDelta is the time the event at index spent working: the gap to the
// previous event of the same invocation.
func WorkDelta(events []*session.Event, index int) time.Duration {
	if index <= 0 || index >= len(events) {
		return 0
	}
	evt, prev := events[index], events[index-1]
	if evt.InvocationID != prev.InvocationID {
		return 0
	}
	if d := evt.Timestamp.Sub(prev.Timestamp); d > 0 {
		return d
	}
	return 0
}

// FmtTokens renders a token count compactly: 1.2M, 3.4k, or the bare number
// below 1000.
func FmtTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// FmtDuration renders elapsed time as seconds under a minute, else m{m}s{s}.
func FmtDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	mins := int(d.Minutes())
	return fmt.Sprintf("%dm%.0fs", mins, d.Seconds()-float64(mins*60))
}

// TrimEnvRegistry drops the scheme and registry host from an environ URI for
// display, leaving "uuid:tag" (plus any query params).
func TrimEnvRegistry(uri string) string {
	uri = strings.TrimPrefix(uri, "oci://")
	if i := strings.Index(uri, "/"); i >= 0 {
		return uri[i+1:]
	}
	return uri
}

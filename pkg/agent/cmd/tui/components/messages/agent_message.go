package messages

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"google.golang.org/adk/v2/session"

	"github.com/verdverm/veg/pkg/agent/cmd/tui/utils"
)

// Deps is the runtime state the message renderers read from. views.Model owns
// every field and the Model methods build a Deps per render; the formatters
// themselves stay free of model plumbing.
type Deps struct {
	CurrEnv          string
	Spinner          func() string
	Processing       func() bool
	Cost             func(eventID string) string
	ToolProgress     map[string]map[int]string
	ToolVerbosity    ToolVerbosity
	ThoughtVerbosity ThoughtVerbosity
}

// InfoStyles are the per-message info-area styles the runtime builds from the
// CUE theme. Each is applied to its slice of the info line.
type InfoStyles struct {
	Marker    lipgloss.Style
	Cache     lipgloss.Style
	Down      lipgloss.Style
	Dur       lipgloss.Style
	Cost      lipgloss.Style
	Env       lipgloss.Style
	TurnStats lipgloss.Style
}

// AgentMessageInfo renders the one-line info area above a message: marker, env,
// usage, elapsed time, turn counters, and cost.
func AgentMessageInfo(d Deps, info InfoStyles, events []*session.Event, index int, complete bool) string {
	evt := events[index]

	elapsed := WorkDuration(events, index)
	marker := IconCheck
	if !complete {
		marker = "\u2026"
		if d.Processing != nil && d.Processing() && d.Spinner != nil {
			marker = d.Spinner()
		}
	}
	line := []string{info.Marker.Render(marker)}

	if currEnv := MessageEnv(events, index, d.CurrEnv); currEnv != "" {
		line = append(line, info.Env.Render(IconEnv+" "+utils.TrimEnvRegistry(currEnv)))
	}
	line = append(line, "\u00b7")

	if usage := evt.UsageMetadata; usage != nil {
		cacheRead := usage.CachedContentTokenCount
		rate := 0.0
		if usage.PromptTokenCount > 0 {
			rate = float64(cacheRead) / float64(usage.PromptTokenCount) * 100
		}
		line = append(line,
			info.Cache.Render(fmt.Sprintf("cache %s/%s", utils.FmtTokens64(int64(cacheRead)), utils.FmtTokens64(int64(usage.PromptTokenCount)))),
			fmt.Sprintf("(%.1f%%)", rate),
			info.Down.Render(fmt.Sprintf("%s %s", IconDown, utils.FmtTokens64(int64(usage.CandidatesTokenCount)))),
		)
	}
	line = append(line, "\u00b7")

	if !complete && d.Processing != nil && d.Processing() {
		elapsed += time.Since(evt.Timestamp)
	}
	if elapsed > 0 {
		line = append(line, info.Dur.Render(utils.FmtDuration(elapsed)))
	}

	// Cumulative [turns:events] counters as of this message, the same pair the
	// session status area reports for the whole session.
	turns := 0
	for i := 0; i <= index && i < len(events); i++ {
		if IsPromptEvent(events[i]) {
			turns++
		}
	}
	line = append(line, info.TurnStats.Render(fmt.Sprintf("%d-%d", turns, index+1)))

	line = append(line, "|")
	cost := ""
	if d.Cost != nil {
		cost = d.Cost(evt.ID)
	}
	line = append(line, info.Cost.Render("$"+cost))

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

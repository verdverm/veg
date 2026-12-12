package views

import (
	"fmt"

	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// costRates are the per-token rates (USD) behind the most recent cost
// computation. They are stored alongside the computed amounts so rendering
// never has to re-read the model cache, and so an amount can never be
// formatted with rates belonging to a different model.
type costRates struct {
	input     float64
	output    float64
	cacheRead float64
}

// priced reports whether the upstream reported any usable rates at all.
func (r costRates) priced() bool {
	return r.input != 0 || r.output != 0 || r.cacheRead != 0
}

// price converts one usage record to USD. Each request is billed on its own
// usage, so a prompt re-sent across turns is billed again, which matches how
// the token columns in the session info area add up.
func (r costRates) price(usage *genai.GenerateContentResponseUsageMetadata) float64 {
	if usage == nil {
		return 0
	}
	uncached := float64(usage.PromptTokenCount - usage.CachedContentTokenCount)
	if uncached < 0 {
		uncached = 0
	}
	return uncached*r.input +
		float64(usage.CachedContentTokenCount)*r.cacheRead +
		float64(usage.CandidatesTokenCount)*r.output
}

// computeSessionCosts prices the current session with the current model's
// fetched metadata. It runs wherever the session stats are refreshed: when a
// session loads, as events stream in, and when the model changes. Every cost
// and context-window value that the chat history, the turn summaries, and the
// session info area display comes from here.
func (m *Model) computeSessionCosts(events []*session.Event) {
	m.costRates = costRates{}
	m.eventCosts = nil
	m.turnCosts = nil
	m.totalCost = 0
	m.contextWindow = 0

	info := m.lookupModelInfo(m.currModel)
	if info == nil {
		return
	}
	m.contextWindow = info.ContextWindow

	rates := costRates{
		input:     info.InputCostPerToken,
		output:    info.OutputCostPerToken,
		cacheRead: info.CacheReadCostPerToken,
	}
	if !rates.priced() {
		// No rates from the upstream: leave everything zero so callers keep
		// their placeholders rather than showing a real-looking $0.0000.
		return
	}
	m.costRates = rates

	eventCosts := make(map[string]float64, len(events))
	var total float64
	for _, evt := range events {
		if evt == nil || evt.UsageMetadata == nil {
			continue
		}
		cost := rates.price(evt.UsageMetadata)
		total += cost
		if evt.ID != "" {
			eventCosts[evt.ID] = cost
		}
	}
	m.eventCosts = eventCosts
	m.totalCost = total

	// Per-turn amounts attach to the same agent message the turn summary
	// line uses, so they are keyed by that anchor's event ID rather than an
	// index, which shifts as streaming events settle.
	turnCosts := make(map[string]float64)
	for _, tr := range completedTurns(m, events) {
		var turn float64
		for i := tr.promptIdx + 1; i <= tr.endIdx && i < len(events); i++ {
			turn += rates.price(events[i].UsageMetadata)
		}
		if anchor := eventID(events, tr.lastAgentIdx); anchor != "" {
			turnCosts[anchor] = turn
		}
	}
	m.turnCosts = turnCosts
}

// eventCost formats the computed cost of a single message. The bool is false
// when the message has no usage or the model is unpriced.
func (m *Model) eventCost(id string) (string, bool) {
	cost, ok := m.eventCosts[id]
	if !ok || !m.costRates.priced() {
		return "-.---", false
	}
	return fmt.Sprintf("%.3f", cost), true
}

// turnCost formats the computed cost of a completed turn.
func (m *Model) turnCost(anchorID string) (string, bool) {
	cost, ok := m.turnCosts[anchorID]
	if !ok || !m.costRates.priced() {
		return "-.---", false
	}
	return fmt.Sprintf("%.3f", cost), true
}

// sessionCost formats the session-wide total.
func (m *Model) sessionCost() (string, bool) {
	if !m.costRates.priced() {
		return "-.---", false
	}
	return fmt.Sprintf("%.3f", m.totalCost), true
}

// recomputeCosts repoints the cost state at the current events and model.
// Used when something other than the event stream changes: a $model switch,
// or the startup /v1/models fetch landing after the session was loaded.
func (m *Model) recomputeCosts() {
	m.computeSessionCosts(m.chatEvents())
}

// maybeRecomputeAfterModelFetch recomputes once, the first time the runtime's
// startup fetch becomes visible. Costs are stored amounts rather than
// render-time math, so without this a session opened before the fetch
// finished would keep its placeholders until the next event arrived.
func (m *Model) maybeRecomputeAfterModelFetch() {
	if m.modelFetchSeen || m.AR == nil || len(m.AR.GetModelInfos()) == 0 {
		return
	}
	m.modelFetchSeen = true
	if m.costRates.priced() {
		return
	}
	m.recomputeCosts()
}

// eventID returns the ID of the event at index, or "" when out of range.
func eventID(events []*session.Event, index int) string {
	if index < 0 || index >= len(events) || events[index] == nil {
		return ""
	}
	return events[index].ID
}

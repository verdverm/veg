package views

import (
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/messages"
	"google.golang.org/adk/v2/session"
)

func renderMessages(m *Model) []string {
	events := m.chatEvents()
	if m.chatHistory == nil {
		m.chatHistory = messages.NewSession()
	}
	ctx := messages.SessionContext{
		Events: events, Deps: m.msgDeps(), InfoStyles: m.msgInfoStyles(),
		Width: m.subwidth, Processing: m.sessionProcessing(), Summaries: messageSummaries(m, events),
	}
	return m.chatHistory.View(ctx)
}

func messageSummaries(m *Model, events []*session.Event) map[int]string {
	summaries := make(map[int]string)
	for _, turn := range completedTurns(m, events) {
		line := m.turnInfoLine(events, turn)
		cost, hasCost := m.turnCost(eventID(events, turn.lastAgentIdx))
		if line == "" && !hasCost {
			continue
		}
		if line == "" {
			line = infoCostStyle.Render("$" + cost)
		} else {
			line = infoTurnStatsStyle.Render(line)
			if hasCost {
				line += " · " + infoCostStyle.Render("$"+cost)
			}
		}
		summaries[turn.lastAgentIdx] = line
	}
	return summaries
}

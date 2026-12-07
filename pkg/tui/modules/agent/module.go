package agent

import (
	"context"
	"fmt"

	"github.com/verdverm/veg/pkg/tui/core"
)

// Module registers the agent pages backed by the mock service. The service
// is a narrow interface; the composition root wires the mock now and a real
// adapter in later phases.
type Module struct {
	theme    core.Theme
	sessions core.SessionsService
}

func NewModule(theme core.Theme, svc core.SessionsService) *Module {
	return &Module{theme: theme, sessions: svc}
}

func (m *Module) Name() string { return "agent" }

func (m *Module) Routes(r *core.Router) error {
	if err := r.Register("agent/sessions", func(_ map[string]string) core.Page {
		return NewSessionsPage(m.theme, m.sessions)
	}); err != nil {
		return err
	}
	if err := r.Register("agent/sessions/:sid/chat", func(p map[string]string) core.Page {
		snap, _ := m.sessions.Get(context.Background(), p["sid"])
		return NewChatPage(m.theme, snap.Summary, snap.History)
	}); err != nil {
		return err
	}
	return r.Register("agent/sessions/:sid/info", func(p map[string]string) core.Page {
		return NewInfoPage(m.theme, p["sid"])
	})
}

func (m *Module) HelpSections() []core.HelpSection {
	return []core.HelpSection{
		{Title: "sessions", Keys: [][2]string{{"\u2191/\u2193", "select"}, {"enter", "chat"}}},
		{Title: "chat", Keys: [][2]string{{"type", "draft (not submitted)"}}},
		{Title: "info", Keys: [][2]string{{"\u2190\u2192", "tabs"}}},
	}
}

func (m *Module) StatusItems() []core.StatusItem {
	sums, _ := m.sessions.List(context.Background())
	var cost float64
	for _, s := range sums {
		cost += s.Cost
	}
	return []core.StatusItem{
		{Text: fmt.Sprintf("%d sessions", len(sums))},
		{Text: fmt.Sprintf("$%.2f", cost)},
	}
}

package agent

import (
	"context"
	"fmt"

	"github.com/verdverm/veg/pkg/tui/core"
)

// Module registers agent pages backed by the mock service.
type Module struct {
	theme    core.Theme
	sessions core.SessionsService
	sums     []core.SessionSummary
}

func NewModule(theme core.Theme, svc core.SessionsService) *Module {
	// This phase intentionally uses fixed in-memory mock data. Real services
	// will be loaded with commands and live in the module store in phase 2.
	sums, _ := svc.List(context.Background())
	return &Module{theme: theme, sessions: svc, sums: sums}
}

func (m *Module) Name() string { return "agent" }

func (m *Module) Routes(r *core.Router) error {
	if err := r.Register("agent/sessions", func(_ map[string]string) core.Page {
		return NewSessionsPage(m.theme, m.sessions)
	}); err != nil {
		return err
	}
	if err := r.Register("agent/sessions/:sid/chat", func(p map[string]string) core.Page {
		snap, err := m.sessions.Get(context.Background(), p["sid"])
		if err != nil {
			snap.Summary.ID = p["sid"]
		}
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
		{Title: "sessions", Keys: [][2]string{{"↑/↓", "select"}, {"enter", "chat"}}},
		{Title: "chat", Keys: [][2]string{{"type", "draft (not submitted)"}}},
		{Title: "info", Keys: [][2]string{{"←/→", "tabs"}}},
	}
}

func (m *Module) StatusItems() []core.StatusItem {
	var cost float64
	for _, s := range m.sums {
		cost += s.Cost
	}
	return []core.StatusItem{
		{Text: fmt.Sprintf("%d sessions", len(m.sums))},
		{Text: fmt.Sprintf("$%.2f", cost)},
	}
}

// PaletteItems supplies real mock-session destinations rather than only a
// hardcoded sample ID for parameterized routes.
func (m *Module) PaletteItems(_ *core.Shell) []core.PaletteItem {
	items := make([]core.PaletteItem, 0, len(m.sums))
	for _, s := range m.sums {
		items = append(items, core.PaletteItem{
			Label: "Chat: " + s.Title,
			Path:  "agent/sessions/" + s.ID + "/chat",
		})
	}
	return items
}

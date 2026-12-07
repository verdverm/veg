package info

import (
	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/agent"
)

// Module re-exports the agent info detail page under its own registration.
type Module struct {
	theme core.Theme
}

func NewModule(theme core.Theme) *Module { return &Module{theme: theme} }

func (m *Module) Name() string { return "info" }

func (m *Module) Routes(r *core.Router) error {
	return r.Register("info/:sid", func(p map[string]string) core.Page {
		return agent.NewInfoPage(m.theme, p["sid"])
	})
}

func (m *Module) HelpSections() []core.HelpSection {
	return []core.HelpSection{{Title: "info", Keys: [][2]string{{"\u2190\u2192", "tabs"}}}}
}

func (m *Module) StatusItems() []core.StatusItem { return nil }

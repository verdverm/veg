package search

import (
	"github.com/verdverm/veg/pkg/tui/core"
)

// Module registers the search placeholder pages.
type Module struct {
	theme core.Theme
}

func NewModule(theme core.Theme) *Module { return &Module{theme: theme} }

func (m *Module) Name() string { return "search" }

func (m *Module) Routes(r *core.Router) error {
	if err := r.Register("search/history", func(_ map[string]string) core.Page {
		return NewHistoryPage(m.theme)
	}); err != nil {
		return err
	}
	return r.Register("search/search", func(_ map[string]string) core.Page {
		return NewSearchPage(m.theme)
	})
}

func (m *Module) HelpSections() []core.HelpSection {
	return []core.HelpSection{{Title: "search", Keys: [][2]string{{"(placeholder)"}}}}
}

func (m *Module) StatusItems() []core.StatusItem { return nil }

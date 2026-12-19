// Package chrome renders the runtime's header and status bar. Both are pure
// string renderers with no model and no state: the runtime owns geometry and
// measured stacking; these produce content.
package chrome

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// CrumbSeparator divides breadcrumb segments in the header.
const CrumbSeparator = " ▸ "

// Header renders `app ▸ seg ▸ seg` on the left and the page title right-aligned
// within width. Both sides are measured, never padded by hand.
func Header(t core.Theme, width int, app string, path string, title string) string {
	segs := make([]string, 0, 4)
	if app != "" {
		segs = append(segs, t.Header().Render(app))
	}
	for _, s := range core.SplitPath(path) {
		segs = append(segs, t.Text().Render(s))
	}
	left := strings.Join(segs, t.Dim().Render(CrumbSeparator))

	if title == "" {
		return left
	}
	right := t.Dim().Render(title)

	inner := max(0, width-lipgloss.Width(left)-lipgloss.Width(right))
	if inner <= 0 {
		return left
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, left, strings.Repeat(" ", inner), right)
}

// StatusBar renders status contributions on the left and the runtime's short help
// on the right. Statuses are pre-rendered strings from module closures, so the
// runtime never reaches into a module for data.
func StatusBar(t core.Theme, width int, statuses []string, hints []key.Binding) string {
	var right []string
	for _, b := range hints {
		if !b.Enabled() {
			continue
		}
		h := b.Help()
		if h.Key == "" {
			continue
		}
		right = append(right, t.Dim().Render(h.Key))
	}
	hintsStr := strings.Join(right, t.Dim().Render("/"))

	left := strings.Join(statuses, t.Dim().Render("  "))

	switch {
	case left == "":
		return hintsStr
	case hintsStr == "":
		return left
	}

	inner := max(0, width-lipgloss.Width(left)-lipgloss.Width(hintsStr))
	if inner <= 0 {
		return left
	}
	return lipgloss.JoinHorizontal(lipgloss.Bottom, left, strings.Repeat(" ", inner), hintsStr)
}

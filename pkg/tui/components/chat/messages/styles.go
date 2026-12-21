package messages

import (
	"strconv"

	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// The renderers below take their styles from the Deps/Context they are given.
// There is no package-level style var: a var block is shared mutable state, so
// two parallel tests (or a light and a dark terminal) would overwrite each
// other's colors, and output would depend on construction order.

func colorStyle(n int) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(strconv.Itoa(n)))
}

// toolInfoStyle is the secondary text inside a tool entry: line ranges, edit
// counts, status words.
func toolInfoStyle(core.Theme) lipgloss.Style { return colorStyle(6) }

// thoughtStyle colors thinking bodies and inline tool payloads.
func thoughtStyle(core.Theme) lipgloss.Style { return colorStyle(8) }

// agentBarStyle colors the bar prefixed to every agent text line.
func agentBarStyle(core.Theme) lipgloss.Style { return colorStyle(2) }

// failureStyle colors the cross and bang markers that flag a failed or
// interrupted call.
func failureStyle(core.Theme) lipgloss.Style { return colorStyle(1) }

func agentRailStyle(t core.Theme) lipgloss.Style {
	return lipgloss.NewStyle().
		Border(lipgloss.NormalBorder(), false, false, false, true).
		BorderForeground(t.Ok().GetForeground()).
		Padding(0, 1)
}

func userBorderStyle(t core.Theme) lipgloss.Style {
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Accent().GetForeground()).
		Padding(0, 1)
}

func userTextStyle(t core.Theme) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(t.Accent().GetForeground())
}

func toolCallStyle(t core.Theme) lipgloss.Style {
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Warn().GetForeground()).
		Padding(0, 1)
}

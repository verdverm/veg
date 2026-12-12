package messages

import (
	"strconv"

	"charm.land/lipgloss/v2"
)

// Styles shared by the message renderers. Colors are fixed ansi-256 values,
// matching the pre-refactor renders.
var (
	toolInfoStyle = colorStyle(6)
	thoughtStyle  = colorStyle(8)

	// funcStyle colors tool entries, which render inside a turn's rail.
	funcStyle = colorStyle(3)

	// failureStyle colors the cross and bang markers, which flag a failed or
	// interrupted call against the entry's yellow text.
	failureStyle = colorStyle(1)
)

// ToolFuncStyle exposes the entry color callers pass as the entry style.
func ToolFuncStyle() lipgloss.Style { return funcStyle }

// ToolInfoStyle exposes the dim color for ranges, line counts, and diff stats
// that ride along a call body.
func ToolInfoStyle() lipgloss.Style { return toolInfoStyle }

func colorStyle(n int) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(strconv.Itoa(n)))
}

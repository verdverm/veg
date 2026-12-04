package tui

import "charm.land/lipgloss/v2"

var (
	docStyle = lipgloss.NewStyle()

	activeTabStyle, inactiveTabStyle, windowStyle = themeStyles(true)
)

func themeStyles(isDark bool) (active, inactive, window lipgloss.Style) {
	lightDark := lipgloss.LightDark(isDark)
	highlightText := lightDark(lipgloss.Color("#a77ef8"), lipgloss.Color("#a083fa"))
	highlightColor := lightDark(lipgloss.Color("#874BFD"), lipgloss.Color("#7D56F4"))

	inactive = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).Padding(0, 1)
	active = inactive.Foreground(highlightText).BorderForeground(highlightColor)
	window = lipgloss.NewStyle().
		BorderForeground(highlightColor).
		Padding(1, 1).
		Align(lipgloss.Left).
		Border(lipgloss.NormalBorder())
	return active, inactive, window
}

func applyTheme(isDark bool) {
	activeTabStyle, inactiveTabStyle, windowStyle = themeStyles(isDark)
}

var activityStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))

var inputStyle = lipgloss.NewStyle().Border(lipgloss.NormalBorder(), true, false, true)
var activityErrStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))

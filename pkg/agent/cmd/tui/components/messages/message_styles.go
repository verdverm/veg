package messages

import "charm.land/lipgloss/v2"

var agentRailStyle = lipgloss.NewStyle().
	Border(lipgloss.NormalBorder(), false, false, false, true).
	BorderForeground(lipgloss.Color("2")).
	Padding(0, 1)

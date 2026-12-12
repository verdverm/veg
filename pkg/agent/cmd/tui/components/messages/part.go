package messages

import tea "charm.land/bubbletea/v2"

// Part is one rendered block inside a Message: agent text, thinking, or a
// tool call with its paired response. A Part owns its rendering entirely;
// the Message forwards messages to it and composes its View.
type Part interface {
	Init() tea.Cmd
	Update(tea.Msg) (Part, tea.Cmd)
	View() string

	// SetWidth lays the part out for the given total line width. Parts never
	// measure the terminal themselves; the Message passes its inner width.
	SetWidth(int)

	// SetStyles applies a theme.
	SetStyles(Styles)

	// Signature condenses every render input into one comparable string.
	// An unchanged Signature between renders means View returns the same
	// output, so parents may skip re-rendering.
	Signature() string
}

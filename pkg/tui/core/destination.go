package core

import (
	tea "charm.land/bubbletea/v2"
)

// Destination is where navigation goes: a concrete path plus the arguments
// that configure it. Args are not path segments - they are what a page needs
// that is not part of its identity, such as view state carried from the caller.
type Destination struct {
	Path string
	Args map[string]string
}

// NavigateMsg asks the runtime to show the given destination. Pages emit it;
// they never reach into runtime state to change the view.
type NavigateMsg struct {
	Path string
	Args map[string]string
}

// Destination returns the message as a Destination.
func (m NavigateMsg) Destination() Destination {
	return Destination{Path: m.Path, Args: m.Args}
}

// GoTo is the path-only form of GoToDest: no arguments.
func GoTo(path string, args map[string]string) tea.Cmd {
	return GoToDest(Destination{Path: path, Args: args})
}

// GoToDest wraps a Destination in a command so a page or dialog can navigate by
// returning a Cmd from Update.
func GoToDest(dest Destination) tea.Cmd {
	return func() tea.Msg { return NavigateMsg{Path: dest.Path, Args: dest.Args} }
}

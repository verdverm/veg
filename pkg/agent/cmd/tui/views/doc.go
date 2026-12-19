// Package views holds every screen of the agent TUI (sessions list,
// chat, session info) and the state they render from: the shared App
// model owns session bookkeeping, streaming projection, costs, and
// git/env stats; pages own their own widgets and interaction.
//
// The runtime in the parent package routes tea.Msg to App.Update, renders
// App.View as one composed layer tree, and owns the program wiring.
package views

// Package messages is the transcript component tree for the chat history.
//
// The hierarchy mirrors the data it renders:
//
//	Session   one per chat, owns Messages, rebuilt from events by the shell
//	Message   one per model event with content, owns Parts, carries the info line
//	Part      text | thinking | tool call/resp, owns its own rendering
//
// Every level is a tea.Model-shaped value: a constructor with options,
// SetWidth/SetHeight, Update, and View() string. The shell (views) feeds data
// in through messages and never reaches into a child to render it. Each
// tool has its own component file (tool_exec.go, tool_fs_read.go, ...); the
// generic frame (marker, name bar, batch pairing, response pairing, verbosity)
// lives in tool.go and is embedded, so a new tool adds a file and a registry
// entry, never a switch case somewhere else.
package messages

// Package messages renders the transcript pieces of the chat history: the
// per-message info line, thoughts, and tool calls with their responses.
// Everything here is a pure formatter over session events: the shell (views)
// supplies model state, theme styles, and verbosity toggles through Deps,
// so this package never reaches back into the model.
package messages

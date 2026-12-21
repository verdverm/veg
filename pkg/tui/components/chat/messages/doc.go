// Package messages renders the chat history pieces: the per-message info line,
// thoughts, and tool calls with their responses.
//
// This is a read-only component package: a renderer is a function of the events
// it is given, the width, the theme, and the verbosity state. Nothing here calls
// back into the module that owns the data, reads a clock, or holds render state,
// so the same inputs always produce the same lines and a test can hand the
// renderers fixture events.
package messages

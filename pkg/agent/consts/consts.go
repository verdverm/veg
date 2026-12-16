// Package consts holds the status vocabulary shared by the agent's tools,
// services, callbacks, and TUI. One list, one package: every tool result that
// carries a "status" field draws its value from here.
package consts

// Tool result statuses. They are siblings: ok is a success, the rest are the
// distinct ways a call did not succeed, so the model and the UI can tell a
// denial from a limit from an exec error without parsing a message.
const (
	StatusOK          = "ok"
	StatusError       = "error"
	StatusNotRun      = "not_run"
	StatusRunning     = "running"
	StatusInterrupted = "interrupted"
	// StatusDenied is a refusal by the permission policy.
	StatusDenied = "denied"
	// StatusLimited is a refusal by a limit.
	StatusLimited = "limited"
)

// StatusCreate marks an environment being created (environ stage activity).
const StatusCreate = "creating"

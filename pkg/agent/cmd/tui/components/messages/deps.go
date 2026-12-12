package messages

import (
	"time"
)

// Deps is the shell state the transcript components read: the live spinner,
// the processing flag, a clock for the elapsed-time counter, the theme, and
// tool and thought verbosity. The shell builds it per render; components
// never reach back into the model.
//
// The functions are closures over the model's current state, so a Deps
// captured at construction must be refreshed by the shell on every render
// (see Session.SetDeps).
type Deps struct {
	Spinner          func() string
	Processing       func() bool
	Since            func(time.Time) time.Duration
	Styles           Styles
	InfoStyles       InfoStyles
	ToolVerbosity    ToolVerbosity
	ThoughtVerbosity ThoughtVerbosity
}

package policy

import "fmt"

// Kind classifies a check's verdict.
type Kind int

const (
	// Allow means the input is permitted under the configured rules.
	Allow Kind = iota
	// Deny means the input is refused; nothing ran (or nothing returned).
	Deny
	// Trim means the input may be used, but its value must be reduced to a limit.
	Trim
	// Stop means the turn or invocation should end.
	Stop
)

func (k Kind) String() string {
	switch k {
	case Allow:
		return "allow"
	case Deny:
		return "deny"
	case Trim:
		return "trim"
	case Stop:
		return "stop"
	default:
		return fmt.Sprintf("kind(%d)", int(k))
	}
}

// Verdict is the single vocabulary every check produces, whether it came from
// a limit or a permission.
type Verdict struct {
	Kind      Kind
	Scope     string // "session", "turn", "step", "tools", "permission"
	Limit     string // "maxOutputTokens", "maxTurns", ...
	Tool      string
	Resource  string // path, command, ... for permissions
	Detail    string // human-readable reason
	Notice    string // Detail + guidance suffix
	Keep      int    // for Trim: tokens or lines to retain; -1 = unchanged
	KeepUnit  string // "tokens" or "lines"
	Remaining int    // for Trim: units of the result discarded beyond the kept prefix; -1 = unknown
	Offset    int    // where the next page starts (units consumed so far)
}

// Allowed reports whether the verdict permits the operation.
func (v Verdict) Allowed() bool { return v.Kind == Allow }

func allowVerdict() Verdict { return Verdict{Kind: Allow, Keep: -1, Remaining: -1} }

// ScopeUsage is one scope's accounting snapshot.
type ScopeUsage struct {
	Turns        int
	Steps        int
	Calls        int
	OutputTokens int
	ToolCalls    map[string]int // per-tool call counts within this scope
}

// Usage is a snapshot of accumulated activity, supplied by whoever owns
// accounting. Checks read it; they never produce or mutate it.
type Usage struct {
	Session ScopeUsage
	Turn    ScopeUsage
}

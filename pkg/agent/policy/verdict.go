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
	Keep      int    // for Trim: units to retain; -1 = unchanged
	KeepUnit  string // UnitTokens for text trims, UnitCalls for a parallel-call trim
	Remaining int    // for Trim: units discarded beyond the kept prefix; -1 = unknown
	Offset    int    // where the next page starts (units consumed so far)
}

// Trim units: the only two `Verdict.KeepUnit` values. tokens cuts text, calls
// cuts a parallel burst; TrimUnits applies tokens, while a calls trim is applied
// by the caller reading Keep (tests drop tool-call parts).
const (
	UnitTokens = "tokens"
	UnitCalls  = "calls"
)

// Allowed reports whether the verdict permits the operation.
func (v Verdict) Allowed() bool { return v.Kind == Allow }

// Tool result status vocabulary for the two policy refusals. Both are
// first-class non-success outcomes, siblings of "error" and "interrupted", so
// the model sees a denial or a limit in the same shape as any other refusal.
const (
	StatusDenied  = "denied"
	StatusLimited = "limited"
)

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

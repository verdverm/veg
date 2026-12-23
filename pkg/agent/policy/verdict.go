package policy

import (
	"fmt"

	"github.com/verdverm/veg/pkg/agent/config"
)

// Kind classifies a verdict. One vocabulary covers limits and permissions.
type Kind int

const (
	// Allow means the input is permitted under the configured rules.
	Allow Kind = iota
	// Filter means the resource is excluded from results while the operation
	// proceeds.
	Filter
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
	case Filter:
		return "filter"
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

// Verdict is the single outcome type every check produces, whether it came
// from a limit or a permission.
type Verdict struct {
	Kind      Kind
	Scope     string // "session", "turn", "step", "tools", "permission"
	Limit     string // "maxOutputTokens", "maxTurns", ...
	Tool      string
	Resource  string                // path, command, ... for permissions
	Rule      config.PermissionRule // matched rule for permission outcomes
	Detail    string                // human-readable reason
	Notice    string                // Detail + guidance suffix (for limits); formatted message (for permission refusals)
	Keep      int                   // for Trim: tokens to retain; -1 = unchanged
	Remaining int                   // for Trim: tokens discarded beyond the kept prefix; -1 = unknown
	Offset    int                   // where the next page starts (tokens consumed so far)
	Text      string                // for output Trim: the kept prefix the caller should use
}

// VerdictError carries a non-Allow Verdict through Go's error return for
// callers (such as tool handlers run outside callbacks) whose signature
// requires an error. Callers can recover the full verdict with errors.As.
type VerdictError struct {
	Verdict Verdict
}

func (e *VerdictError) Error() string {
	if e.Verdict.Notice != "" {
		return e.Verdict.Notice
	}
	return e.Verdict.Detail
}

// Allowed reports whether the verdict permits the operation.
func (v Verdict) Allowed() bool { return v.Kind == Allow }

func allowVerdict() Verdict { return Verdict{Kind: Allow, Keep: -1, Remaining: -1} }

// permissionVerdict starts a permission outcome for one resource, permitted
// until a rule decides otherwise.
func permissionVerdict(tool, resource string) Verdict {
	return Verdict{Kind: Allow, Tool: tool, Resource: resource, Keep: -1, Remaining: -1}
}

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

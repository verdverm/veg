package policy

import (
	"fmt"
	"strings"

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
	Trace     *DenialTrace          // why a permission check refused, for multi-stage shell checks
}

// DenialTrace records how a permission verdict was reached so callers can
// explain multi-stage checks (features, decomposition, inner commands,
// environment expansion, and post-exec publication) instead of only the final
// rule that matched.
type DenialTrace struct {
	Stage             string   `json:"stage"` // feature_gate, decomposition, pattern, expanded_pattern, post_exec_fs
	Decomposed        int      `json:"decomposed"`
	CommandsChecked   int      `json:"commandsChecked"`
	ExpandedChecked   int      `json:"expandedChecked"`
	EnvVars           int      `json:"envVars"`
	Assignments       int      `json:"assignments"`
	PatternsChecked   int      `json:"patternsChecked"`
	BatchIndex        int      `json:"batchIndex,omitempty"`      // 0-based index of refused request
	BatchSize         int      `json:"batchSize,omitempty"`       // total requests in the batch
	PriorScriptsRun   int      `json:"priorScriptsRun,omitempty"` // scripts that executed and published before this refusal
	Notes             []string `json:"notes,omitempty"`           // ordered human-readable trace notes
}

// Summary renders a compact, model-readable summary of the checks that led
// to this denial, or "" when there is no trace metadata.
func (t *DenialTrace) Summary() string {
	if t == nil {
		return ""
	}
	var parts []string
	parts = append(parts, "stage="+t.Stage)
	if t.BatchSize > 0 && t.BatchIndex >= 0 {
		parts = append(parts, fmt.Sprintf("request %d/%d (%d prior script(s) ran and published)", t.BatchIndex+1, t.BatchSize, t.PriorScriptsRun))
	}
	if t.Decomposed > 0 || t.CommandsChecked > 0 {
		parts = append(parts, fmt.Sprintf("%d decomposed/%d total simple commands", t.Decomposed, t.CommandsChecked))
	}
	if t.PatternsChecked > 0 {
		parts = append(parts, fmt.Sprintf("%d regex rules consulted", t.PatternsChecked))
	}
	if t.ExpandedChecked > 0 || t.EnvVars > 0 || t.Assignments > 0 {
		parts = append(parts, fmt.Sprintf("%d expanded forms from %d env vars + %d assignments", t.ExpandedChecked, t.EnvVars, t.Assignments))
	}
	for _, note := range t.Notes {
		parts = append(parts, note)
	}
	return strings.Join(parts, "; ")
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

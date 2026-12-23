package config

import (
	"encoding/json"
	"fmt"
	"sort"
)

// Policy consolidates the agent's limits, permissions, guidance, and trim
// configuration. The groups are peers; a scope is always ordered session,
// turn, step, tools (biggest scope to smallest).
type Policy struct {
	ParallelToolCalls *bool       `json:"parallelToolCalls,omitempty"`
	Limits            Limits      `json:"limits"`
	Permissions       Permissions `json:"permissions,omitempty"`
	Guidance          Guidance    `json:"guidance"`
	Trim              Trim        `json:"trim"`
}

// --- limits: per-scope caps; nil inherits a default, -1 disables a limit ----

// LimitSet bound output, batch cardinality, and tool call/response pairs.
type LimitSet struct {
	MaxOutputTokens *int `json:"maxOutputTokens,omitempty"`
	MaxBatchSize    *int `json:"maxBatchSize,omitempty"`
	MaxToolCalls    *int `json:"maxToolCalls,omitempty"`
}

// SessionLimits bound the conversation's aggregate. Batch size is tool-scope
// only, so it is not a field here.
type SessionLimits struct {
	MaxOutputTokens *int `json:"maxOutputTokens,omitempty"`
	MaxToolCalls    *int `json:"maxToolCalls,omitempty"`
	MaxSteps        *int `json:"maxSteps,omitempty"` // model round trips in the whole session
	MaxTurns        *int `json:"maxTurns,omitempty"` // user/assistant pairs
}

// TurnLimits bound one invocation's aggregate. Batch size is tool-scope only.
type TurnLimits struct {
	MaxOutputTokens *int `json:"maxOutputTokens,omitempty"`
	MaxToolCalls    *int `json:"maxToolCalls,omitempty"`
	MaxSteps        *int `json:"maxSteps,omitempty"` // model round trips in one invocation
}

// StepLimits bound one model round trip (the old `event` scope).
type StepLimits struct {
	MaxOutputTokens *int `json:"maxOutputTokens,omitempty"` // max size of one response part
	MaxToolCalls    *int `json:"maxToolCalls,omitempty"`    // parallel tool calls one response may request
}

// ToolLimitRule holds per-tool limits, selected like permissions.
type ToolLimitRule struct {
	MaxOutputTokens *int `json:"maxOutputTokens,omitempty"`
	MaxBatchSize    *int `json:"maxBatchSize,omitempty"`
	MaxToolCalls    *int `json:"maxToolCalls,omitempty"`
}

// ToolLimitConfig holds the tool-level limits plus per-selector rules, all in
// one flat object in the schema (maxOutputTokens and friends sit beside
// "*", "fs_*", fs_read, exec, ...).
type ToolLimitConfig struct {
	Limits LimitSet                 `json:"-"`
	Rules  map[string]ToolLimitRule `json:"-"`
}

// Limits replaces project defaults when present on an agent. An empty agent
// policy therefore means "use built-in defaults", not "inherit project".
type Limits struct {
	Session SessionLimits   `json:"session"`
	Turn    TurnLimits      `json:"turn"`
	Step    StepLimits      `json:"step"`
	Tools   ToolLimitConfig `json:"tools"`
}

type TokenizerConfig struct {
	Provider string `json:"provider,omitempty"`
	Local    struct {
		Encoding string `json:"encoding,omitempty"`
	} `json:"local,omitempty"`
	HTTP struct {
		Model    string `json:"model,omitempty"`
		Endpoint string `json:"endpoint,omitempty"`
	} `json:"http,omitempty"`
}

// THIS IS SOME REAL GOOD SLOP...
func intp(v int) *int { return &v }

func mergeLimitSet(base, override LimitSet) LimitSet {
	out := base
	if override.MaxOutputTokens != nil {
		out.MaxOutputTokens = override.MaxOutputTokens
	}
	if override.MaxBatchSize != nil {
		out.MaxBatchSize = override.MaxBatchSize
	}
	if override.MaxToolCalls != nil {
		out.MaxToolCalls = override.MaxToolCalls
	}
	return out
}

func mergeRule(base, override ToolLimitRule) ToolLimitRule {
	out := base
	if override.MaxOutputTokens != nil {
		out.MaxOutputTokens = override.MaxOutputTokens
	}
	if override.MaxBatchSize != nil {
		out.MaxBatchSize = override.MaxBatchSize
	}
	if override.MaxToolCalls != nil {
		out.MaxToolCalls = override.MaxToolCalls
	}
	return out
}

func MergeLimits(base, override Limits) Limits {
	out := base

	if override.Session.MaxOutputTokens != nil {
		out.Session.MaxOutputTokens = override.Session.MaxOutputTokens
	}
	if override.Session.MaxToolCalls != nil {
		out.Session.MaxToolCalls = override.Session.MaxToolCalls
	}
	if override.Session.MaxSteps != nil {
		out.Session.MaxSteps = override.Session.MaxSteps
	}
	if override.Session.MaxTurns != nil {
		out.Session.MaxTurns = override.Session.MaxTurns
	}
	if override.Turn.MaxOutputTokens != nil {
		out.Turn.MaxOutputTokens = override.Turn.MaxOutputTokens
	}
	if override.Turn.MaxToolCalls != nil {
		out.Turn.MaxToolCalls = override.Turn.MaxToolCalls
	}
	if override.Turn.MaxSteps != nil {
		out.Turn.MaxSteps = override.Turn.MaxSteps
	}
	if override.Step.MaxOutputTokens != nil {
		out.Step.MaxOutputTokens = override.Step.MaxOutputTokens
	}
	if override.Step.MaxToolCalls != nil {
		out.Step.MaxToolCalls = override.Step.MaxToolCalls
	}
	out.Tools.Limits = mergeLimitSet(base.Tools.Limits, override.Tools.Limits)
	if override.Tools.Rules != nil {
		out.Tools.Rules = make(map[string]ToolLimitRule, len(base.Tools.Rules)+len(override.Tools.Rules))
		for k, v := range base.Tools.Rules {
			out.Tools.Rules[k] = v
		}
		for k, v := range override.Tools.Rules {
			out.Tools.Rules[k] = mergeRule(out.Tools.Rules[k], v)
		}
	}
	return out
}

func DefaultLimits() Limits {
	return Limits{
		Turn: TurnLimits{
			MaxSteps:        intp(200),
			MaxOutputTokens: intp(-1),
		},
		Step: StepLimits{
			MaxToolCalls: intp(10),
		},
		Tools: ToolLimitConfig{
			Limits: LimitSet{MaxOutputTokens: intp(5000), MaxBatchSize: intp(10)},
		},
	}
}

// ParallelEnabled reports whether parallel tool execution is enabled;
// sequential execution is the default when unset.
func (p Policy) ParallelEnabled() bool {
	return p.ParallelToolCalls != nil && *p.ParallelToolCalls
}

// ResolvePolicy picks the agent policy (which replaces the project policy
// entirely) and merges the built-in limit defaults underneath it.
func ResolvePolicy(project Policy, agent *Policy) Policy {
	chosen := project
	if agent != nil {
		chosen = *agent
	}
	chosen.Limits = MergeLimits(DefaultLimits(), chosen.Limits)
	return chosen
}

// --- guidance: same scope tree, free-text per limit ------------------------

// GuidanceSet supplements the generated notice for one kind of tool limit.
type GuidanceSet struct {
	MaxOutputTokens string `json:"maxOutputTokens,omitempty"`
	MaxBatchSize    string `json:"maxBatchSize,omitempty"`
	MaxToolCalls    string `json:"maxToolCalls,omitempty"`
}

type SessionGuidance struct {
	MaxOutputTokens string `json:"maxOutputTokens,omitempty"`
	MaxToolCalls    string `json:"maxToolCalls,omitempty"`
	MaxSteps        string `json:"maxSteps,omitempty"`
	MaxTurns        string `json:"maxTurns,omitempty"`
}

type TurnGuidance struct {
	MaxOutputTokens string `json:"maxOutputTokens,omitempty"`
	MaxToolCalls    string `json:"maxToolCalls,omitempty"`
	MaxSteps        string `json:"maxSteps,omitempty"`
}

type StepGuidance struct {
	MaxOutputTokens string `json:"maxOutputTokens,omitempty"`
	MaxToolCalls    string `json:"maxToolCalls,omitempty"`
}

// ToolGuidanceRule holds per-tool guidance, selected like permissions.
type ToolGuidanceRule struct {
	MaxOutputTokens string `json:"maxOutputTokens,omitempty"`
	MaxBatchSize    string `json:"maxBatchSize,omitempty"`
	MaxToolCalls    string `json:"maxToolCalls,omitempty"`
}

// ToolGuidanceConfig holds the tool-level guidance plus per-selector rules.
type ToolGuidanceConfig struct {
	Guidance GuidanceSet                 `json:"-"`
	Rules    map[string]ToolGuidanceRule `json:"-"`
}

// Guidance mirrors Limits, but each field customizes only the corresponding
// limit notice. The most specific configured guidance supplements the default.
type Guidance struct {
	Session SessionGuidance    `json:"session"`
	Turn    TurnGuidance       `json:"turn"`
	Step    StepGuidance       `json:"step"`
	Tools   ToolGuidanceConfig `json:"tools"`
}

// --- trim: how to cut when a limit is hit; inherits upward to session ------

// TrimSpec says how to cut an over-limit result: keep the first N tokens.
type TrimSpec struct {
	First int `json:"first"` // keep the first N tokens
}

// Trim is optional at every scope. A scope without a trim spec uses the level
// above it, walking up to the session.
type Trim struct {
	Session *TrimSpec `json:"session,omitempty"`
	Turn    *TrimSpec `json:"turn,omitempty"`
	Step    *TrimSpec `json:"step,omitempty"`
	Tools   *TrimSpec `json:"tools,omitempty"`
}

// --- JSON decoding for the flat selector maps ------------------------------

func (t *ToolLimitConfig) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("tool limits: %w", err)
	}
	t.Rules = make(map[string]ToolLimitRule)
	for name, value := range raw {
		switch name {
		case "maxOutputTokens":
			v, err := rawInt(value)
			if err != nil {
				return fmt.Errorf("tool limits: %s: %w", name, err)
			}
			t.Limits.MaxOutputTokens = v
		case "maxBatchSize":
			v, err := rawInt(value)
			if err != nil {
				return fmt.Errorf("tool limits: %s: %w", name, err)
			}
			t.Limits.MaxBatchSize = v
		case "maxToolCalls":
			v, err := rawInt(value)
			if err != nil {
				return fmt.Errorf("tool limits: %s: %w", name, err)
			}
			t.Limits.MaxToolCalls = v
		default:
			var rule ToolLimitRule
			if err := json.Unmarshal(value, &rule); err != nil {
				return fmt.Errorf("tool limit selector %q: %w", name, err)
			}
			t.Rules[name] = rule
		}
	}
	return nil
}

func (t ToolLimitConfig) MarshalJSON() ([]byte, error) {
	raw := make(map[string]any, len(t.Rules)+3)
	if t.Limits.MaxOutputTokens != nil {
		raw["maxOutputTokens"] = *t.Limits.MaxOutputTokens
	}
	if t.Limits.MaxBatchSize != nil {
		raw["maxBatchSize"] = *t.Limits.MaxBatchSize
	}
	if t.Limits.MaxToolCalls != nil {
		raw["maxToolCalls"] = *t.Limits.MaxToolCalls
	}
	for name, rule := range t.Rules {
		raw[name] = rule
	}
	return json.Marshal(raw)
}

func (t *ToolGuidanceConfig) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("tool guidance: %w", err)
	}
	t.Rules = make(map[string]ToolGuidanceRule)
	for name, value := range raw {
		switch name {
		case "maxOutputTokens":
			v, err := rawString(value)
			if err != nil {
				return fmt.Errorf("tool guidance: %s: %w", name, err)
			}
			t.Guidance.MaxOutputTokens = v
		case "maxBatchSize":
			v, err := rawString(value)
			if err != nil {
				return fmt.Errorf("tool guidance: %s: %w", name, err)
			}
			t.Guidance.MaxBatchSize = v
		case "maxToolCalls":
			v, err := rawString(value)
			if err != nil {
				return fmt.Errorf("tool guidance: %s: %w", name, err)
			}
			t.Guidance.MaxToolCalls = v
		default:
			var rule ToolGuidanceRule
			if err := json.Unmarshal(value, &rule); err != nil {
				return fmt.Errorf("tool guidance selector %q: %w", name, err)
			}
			t.Rules[name] = rule
		}
	}
	return nil
}

func (t ToolGuidanceConfig) MarshalJSON() ([]byte, error) {
	raw := make(map[string]any, len(t.Rules)+3)
	if t.Guidance.MaxOutputTokens != "" {
		raw["maxOutputTokens"] = t.Guidance.MaxOutputTokens
	}
	if t.Guidance.MaxBatchSize != "" {
		raw["maxBatchSize"] = t.Guidance.MaxBatchSize
	}
	if t.Guidance.MaxToolCalls != "" {
		raw["maxToolCalls"] = t.Guidance.MaxToolCalls
	}
	for name, rule := range t.Rules {
		raw[name] = rule
	}
	return json.Marshal(raw)
}

// rawInt decodes one integer scalar from a flat selector map. A malformed
// value is an error, not an unset limit: silently dropping a cap the user
// wrote is worse than refusing the config.
func rawInt(value json.RawMessage) (*int, error) {
	var v int
	if err := json.Unmarshal(value, &v); err != nil {
		return nil, fmt.Errorf("must be an integer: %w", err)
	}
	return &v, nil
}

func rawString(value json.RawMessage) (string, error) {
	var v string
	if err := json.Unmarshal(value, &v); err != nil {
		return "", fmt.Errorf("must be a string: %w", err)
	}
	return v, nil
}

// OrderedToolSelectors applies the same precedence as permissions: broad
// groups first, exact tool names last.
func OrderedToolSelectors[T any](tool string, rules map[string]T) []string {
	candidates := []string{"*"}
	if len(tool) > 3 && tool[:3] == "fs_" {
		candidates = append(candidates, "fs_*")
		switch tool {
		case "fs_read", "fs_list", "fs_glob", "fs_grep":
			candidates = append(candidates, "fs_ro")
		default:
			candidates = append(candidates, "fs_rw")
		}
	}
	candidates = append(candidates, tool)
	ordered := make([]string, 0, len(candidates))
	for _, selector := range candidates {
		if _, ok := rules[selector]; ok {
			ordered = append(ordered, selector)
		}
	}
	return ordered
}

// --- validation -------------------------------------------------------------

func validateLimit(name string, value *int) error {
	if value != nil && *value < -1 {
		return fmt.Errorf("%s must be -1 or greater", name)
	}
	return nil
}

func validateLimitSet(name string, limits LimitSet) error {
	for field, value := range map[string]*int{
		"maxOutputTokens": limits.MaxOutputTokens,
		"maxBatchSize":    limits.MaxBatchSize,
		"maxToolCalls":    limits.MaxToolCalls,
	} {
		if value != nil && *value < -1 {
			return fmt.Errorf("%s.%s must be -1 or greater", name, field)
		}
	}
	return nil
}

func ValidateLimits(l Limits) error {
	if err := validateLimitSet("tools", l.Tools.Limits); err != nil {
		return err
	}
	for _, field := range []struct {
		name  string
		value *int
	}{
		{"session.maxOutputTokens", l.Session.MaxOutputTokens},
		{"session.maxToolCalls", l.Session.MaxToolCalls},
		{"session.maxSteps", l.Session.MaxSteps},
		{"session.maxTurns", l.Session.MaxTurns},
		{"turn.maxOutputTokens", l.Turn.MaxOutputTokens},
		{"turn.maxToolCalls", l.Turn.MaxToolCalls},
		{"turn.maxSteps", l.Turn.MaxSteps},
		{"step.maxOutputTokens", l.Step.MaxOutputTokens},
		{"step.maxToolCalls", l.Step.MaxToolCalls},
	} {
		if err := validateLimit(field.name, field.value); err != nil {
			return err
		}
	}
	selectors := make([]string, 0, len(l.Tools.Rules))
	for selector := range l.Tools.Rules {
		selectors = append(selectors, selector)
		if !ValidToolSelector(selector) {
			return fmt.Errorf("invalid tool limit selector %q", selector)
		}
	}
	sort.Strings(selectors)
	for _, selector := range selectors {
		rule := l.Tools.Rules[selector]
		for name, field := range map[string]*int{
			"maxOutputTokens": rule.MaxOutputTokens,
			"maxBatchSize":    rule.MaxBatchSize,
			"maxToolCalls":    rule.MaxToolCalls,
		} {
			if field != nil && *field < -1 {
				return fmt.Errorf("tools.%s.%s must be -1 or greater", selector, name)
			}
		}
	}
	return nil
}

func ValidateGuidance(g Guidance) error {
	for selector := range g.Tools.Rules {
		if !ValidToolSelector(selector) {
			return fmt.Errorf("invalid tool guidance selector %q", selector)
		}
	}
	return nil
}

func ValidateTrim(t Trim) error {
	for scope, spec := range map[string]*TrimSpec{
		"session": t.Session,
		"turn":    t.Turn,
		"step":    t.Step,
		"tools":   t.Tools,
	} {
		if spec == nil {
			continue
		}
		if spec.First <= 0 {
			return fmt.Errorf("trim.%s.first must be greater than zero", scope)
		}
	}
	return nil
}

func ValidatePolicy(p Policy) error {
	if err := ValidateLimits(p.Limits); err != nil {
		return err
	}
	if err := ValidateGuidance(p.Guidance); err != nil {
		return err
	}
	return ValidateTrim(p.Trim)
}

func ValidToolSelector(selector string) bool {
	switch selector {
	case "*", "fs_*", "fs_ro", "fs_rw", "exec",
		"fs_read", "fs_list", "fs_glob", "fs_grep", "fs_write", "fs_edit", "fs_del":
		return true
	default:
		return false
	}
}

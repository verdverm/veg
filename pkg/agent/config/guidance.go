package config

// UnitGuidance supplements the generated notice for one kind of limit.
type UnitGuidance struct {
	MaxOutputTokens string `json:"maxOutputTokens,omitempty"`
	MaxBatchSize    string `json:"maxBatchSize,omitempty"`
	MaxToolCalls    string `json:"maxToolCalls,omitempty"`
}

type SessionGuidance struct {
	UnitGuidance `json:",inline"`
	MaxTurns     string `json:"maxTurns,omitempty"`
	MaxSteps     string `json:"maxSteps,omitempty"`
}

type TurnGuidance struct {
	UnitGuidance `json:",inline"`
	MaxSteps     string `json:"maxSteps,omitempty"`
}

type SessionGuidanceConfig struct {
	Limits SessionGuidance `json:"limits"`
	Turn   TurnGuidance    `json:"turn"`
	Event  UnitGuidance    `json:"event"`
}

type ToolGuidanceRule struct {
	Guidance UnitGuidance `json:"guidance"`
}

type ToolGuidanceConfig struct {
	Guidance UnitGuidance                `json:"guidance"`
	Rules    map[string]ToolGuidanceRule `json:"-"`
}

// Guidance mirrors Limits, but each field customizes only the corresponding
// limit notice. The most specific configured guidance supplements the default.
type Guidance struct {
	Session SessionGuidanceConfig `json:"session"`
	Tools   ToolGuidanceConfig    `json:"tools"`
}

func mergeUnitGuidance(base, override UnitGuidance) UnitGuidance {
	if override.MaxOutputTokens != "" {
		base.MaxOutputTokens = override.MaxOutputTokens
	}
	if override.MaxBatchSize != "" {
		base.MaxBatchSize = override.MaxBatchSize
	}
	if override.MaxToolCalls != "" {
		base.MaxToolCalls = override.MaxToolCalls
	}
	return base
}

func MergeGuidance(base, override Guidance) Guidance {
	out := base
	out.Session.Limits.UnitGuidance = mergeUnitGuidance(base.Session.Limits.UnitGuidance, override.Session.Limits.UnitGuidance)
	out.Session.Turn.UnitGuidance = mergeUnitGuidance(base.Session.Turn.UnitGuidance, override.Session.Turn.UnitGuidance)
	out.Session.Event = mergeUnitGuidance(base.Session.Event, override.Session.Event)
	out.Tools.Guidance = mergeUnitGuidance(base.Tools.Guidance, override.Tools.Guidance)
	if override.Session.Limits.MaxTurns != "" {
		out.Session.Limits.MaxTurns = override.Session.Limits.MaxTurns
	}
	if override.Session.Limits.MaxSteps != "" {
		out.Session.Limits.MaxSteps = override.Session.Limits.MaxSteps
	}
	if override.Session.Turn.MaxSteps != "" {
		out.Session.Turn.MaxSteps = override.Session.Turn.MaxSteps
	}
	if override.Tools.Rules != nil {
		out.Tools.Rules = make(map[string]ToolGuidanceRule, len(base.Tools.Rules)+len(override.Tools.Rules))
		for name, rule := range base.Tools.Rules {
			out.Tools.Rules[name] = rule
		}
		for name, rule := range override.Tools.Rules {
			out.Tools.Rules[name] = ToolGuidanceRule{Guidance: mergeUnitGuidance(out.Tools.Rules[name].Guidance, rule.Guidance)}
		}
	}
	return out
}

package config

// UnitLimits bound output, batch cardinality, and tool call/response pairs.
// Nil inherits a default; -1 explicitly disables a limit.
type UnitLimits struct {
	MaxOutputTokens *int `json:"maxOutputTokens,omitempty"`
	MaxBatchSize    *int `json:"maxBatchSize,omitempty"`
	MaxToolCalls    *int `json:"maxToolCalls,omitempty"`
}

type SessionLimits struct {
	UnitLimits `json:",inline"`
	MaxTurns   *int `json:"maxTurns,omitempty"`
	MaxSteps   *int `json:"maxSteps,omitempty"`
}

type TurnLimits struct {
	UnitLimits `json:",inline"`
	MaxSteps   *int `json:"maxSteps,omitempty"`
}

type SessionLimitConfig struct {
	Limits SessionLimits `json:"limits"`
	Turn   TurnLimits    `json:"turn"`
	Event  UnitLimits    `json:"event"`
}

type ToolLimitRule struct {
	Limits UnitLimits `json:"limits"`
}

type ToolLimitConfig struct {
	Limits UnitLimits               `json:"limits"`
	Rules  map[string]ToolLimitRule `json:"-"`
}

// Limits replaces project defaults when present on an agent. An empty agent
// policy therefore means "use built-in defaults", not "inherit project".
type Limits struct {
	Session SessionLimitConfig `json:"session"`
	Tools   ToolLimitConfig    `json:"tools"`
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

func intp(v int) *int { return &v }

func mergeUnit(base, override UnitLimits) UnitLimits {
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
	out.Session.Limits.UnitLimits = mergeUnit(base.Session.Limits.UnitLimits, override.Session.Limits.UnitLimits)
	out.Session.Turn.UnitLimits = mergeUnit(base.Session.Turn.UnitLimits, override.Session.Turn.UnitLimits)
	out.Session.Event = mergeUnit(base.Session.Event, override.Session.Event)
	out.Tools.Limits = mergeUnit(base.Tools.Limits, override.Tools.Limits)
	if override.Session.Limits.MaxTurns != nil {
		out.Session.Limits.MaxTurns = override.Session.Limits.MaxTurns
	}
	if override.Session.Limits.MaxSteps != nil {
		out.Session.Limits.MaxSteps = override.Session.Limits.MaxSteps
	}
	if override.Session.Turn.MaxSteps != nil {
		out.Session.Turn.MaxSteps = override.Session.Turn.MaxSteps
	}
	if override.Tools.Rules != nil {
		out.Tools.Rules = make(map[string]ToolLimitRule, len(base.Tools.Rules)+len(override.Tools.Rules))
		for k, v := range base.Tools.Rules {
			out.Tools.Rules[k] = v
		}
		for k, v := range override.Tools.Rules {
			out.Tools.Rules[k] = ToolLimitRule{Limits: mergeUnit(out.Tools.Rules[k].Limits, v.Limits)}
		}
	}
	return out
}

func DefaultLimits() Limits {
	return Limits{
		Session: SessionLimitConfig{
			Turn:  TurnLimits{MaxSteps: intp(100), UnitLimits: UnitLimits{MaxOutputTokens: intp(62500)}},
			Event: UnitLimits{MaxToolCalls: intp(10)},
		},
		Tools: ToolLimitConfig{
			Limits: UnitLimits{MaxOutputTokens: intp(10500), MaxBatchSize: intp(10)},
		},
	}
}

func ResolveLimits(project Limits, agent *Limits) Limits {
	if agent != nil {
		return MergeLimits(DefaultLimits(), *agent)
	}
	return MergeLimits(DefaultLimits(), project)
}

func ResolveGuidance(project Guidance, agent *Guidance) Guidance {
	if agent != nil {
		return *agent
	}
	return project
}

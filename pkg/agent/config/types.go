package config

import (
	"encoding/json"
	"fmt"

	"cuelang.org/go/cue"
	"github.com/verdverm/veg/pkg/templates"
)

func NewConfig() *Config {
	return &Config{
		Presets:   make(map[string]Preset),
		Providers: make(map[string]Model),
		Models:    make(map[string]Model),
		Agents:    make(map[string]Agent),
		Tools:     make(map[string]Tool),
		Toolsets:  make(map[string]Toolset),
		Environs:  make(map[string]Environ),
		Embeds:    make(map[string]string),
		EmbedDir:  ".veg/embed", // temp default, we need both local and imported through CUE (or maybe just the later)
		AgentsMD:  make(map[string]string),
		Templates: make(templates.TemplateMap),
	}
}

type Config struct {
	Defaults SessionDefaults   `json:"defaults"`
	Presets  map[string]Preset `json:"presets"`

	// Limits guards how much tool output may enter the context.
	Limits ToolLimits `json:"limits"`

	// Permissions is the project default for agents without their own rules.
	Permissions Permissions `json:"permissions,omitempty"`

	Providers map[string]Model `json:"providers"`

	Models   map[string]Model   `json:"models"`
	Agents   map[string]Agent   `json:"agents"`
	Tools    map[string]Tool    `json:"tools"`
	Toolsets map[string]Toolset `json:"toolsets"`
	Environs map[string]Environ `json:"environs"`

	Embeds   map[string]string `json:"embeds"`
	EmbedDir string            `json:"embedDir"`

	// agents instruction files not tied to a project / dir / env?
	AgentsMD map[string]string `json:"agentsMD"`

	// todo, skills and all that

	Templates templates.TemplateMap `json:"-"`
}

type Agent struct {
	// proxy to adk fields
	Name        string   `json:"name"`
	Model       string   `json:"model"`
	Description string   `json:"description"`
	PromptFiles []string `json:"promptFiles"`

	Tools     []string `json:"tools"`
	Toolsets  []string `json:"toolsets"`
	Mcp       []string `json:"mcp"`
	SubAgents []string `json:"subagents"`

	// Limits overrides the global limits for this agent.
	Limits ToolLimits `json:"limits"`

	// Permissions replaces the project defaults when set for this agent.
	Permissions *Permissions `json:"permissions,omitempty"`

	// veg concepts, some of this is more tied to the session, but every session starts with an agent
	AutoLoadWorkdir bool   `json:"autoLoadWorkdir"`   // we need a way to say yay/nay to mounting the local dir, we don't need it for many queries
	Environ         string `json:"environ,omitempty"` // what is the agent default, none means no container

	// agent specific extra md files, eventually more?
	AgentsMD map[string]string `json:"-"`
	Project  ProjectConfig     `json:"-"`
}

type PermissionEffect string

const (
	PermissionAllow      PermissionEffect = "allow"
	PermissionDeny       PermissionEffect = "deny"
	PermissionDenyStrict PermissionEffect = "deny-strict"
	PermissionDenyFilter PermissionEffect = "deny-filter"
)

type Permissions map[string]ToolPermissions

type ToolPermissions struct {
	Patterns  []PermissionPattern `json:"-"`
	Features  ExecFeatures        `json:"features,omitempty"`
	EnforceFS *bool               `json:"enforceFSPermissions,omitempty"`
}

// ExecFeatures controls shell constructs independently of command patterns.
// CUE resolves unset flags to features.allowDefault before decoding.
type ExecFeatures struct {
	AllowHeredocs            bool `json:"allowHeredocs,omitempty"`
	AllowCommandSubstitution bool `json:"allowCommandSubstitution,omitempty"`
	AllowProcessSubstitution bool `json:"allowProcessSubstitution,omitempty"`
	AllowSubshells           bool `json:"allowSubshells,omitempty"`
	AllowControlFlow         bool `json:"allowControlFlow,omitempty"`
	AllowFunctions           bool `json:"allowFunctions,omitempty"`
	AllowBackground          bool `json:"allowBackground,omitempty"`
	AllowPipelines           bool `json:"allowPipelines,omitempty"`
	AllowAndOr               bool `json:"allowAndOr,omitempty"`
	AllowSequences           bool `json:"allowSequences,omitempty"`
	AllowArithmetic          bool `json:"allowArithmetic,omitempty"`
	AllowRedirections        bool `json:"allowRedirections,omitempty"`
	AllowInputRedirects      bool `json:"allowInputRedirects,omitempty"`
	AllowOutputRedirects     bool `json:"allowOutputRedirects,omitempty"`
	AllowExpansions          bool `json:"allowExpansions,omitempty"`
	AllowEvaluation          bool `json:"allowEvaluation,omitempty"`
}

// UnmarshalJSON decodes each pattern as a [pattern, effect] pair.
func (p *ToolPermissions) UnmarshalJSON(data []byte) error {
	type rawToolPermissions struct {
		Patterns  [][2]string  `json:"patterns"`
		Features  ExecFeatures `json:"features,omitempty"`
		EnforceFS *bool        `json:"enforceFSPermissions,omitempty"`
	}
	var raw rawToolPermissions
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("tool permissions: %w", err)
	}
	p.Features, p.EnforceFS = raw.Features, raw.EnforceFS
	p.Patterns = make([]PermissionPattern, len(raw.Patterns))
	for i, pair := range raw.Patterns {
		p.Patterns[i] = PermissionPattern{Pattern: pair[0], Effect: PermissionEffect(pair[1])}
	}
	return nil
}

type PermissionPattern struct {
	Pattern string           `json:"pattern"`
	Effect  PermissionEffect `json:"effect"`
}

type PermissionRule struct {
	Tool string `json:"tool"`
	PermissionPattern
}

// ToolLimits bounds how much a model can pull into the context at once.
// Zero or unset means the default from DefaultToolLimits; a negative value
// disables that limit.
type ToolLimits struct {
	// MaxToolCalls bounds the tool calls allowed in a single model message.
	MaxToolCalls int `json:"maxToolCalls"`
	// MaxBatchRequests bounds the requests array of any batch tool.
	MaxBatchRequests int `json:"maxBatchRequests"`
	// MaxOutputBytes bounds one request's output, per tool unless overridden.
	MaxOutputBytes int `json:"maxOutputBytes"`
	// MaxTurnOutputBytes bounds all tool output accumulated in one invocation.
	MaxTurnOutputBytes int `json:"maxTurnOutputBytes"`
	// MaxReadsPerTurn bounds full-file reads (no line range) per invocation.
	MaxReadsPerTurn int `json:"maxReadsPerTurn"`
	// OutputLimits overrides MaxOutputBytes per tool name.
	OutputLimits map[string]int `json:"outputLimits"`
	// Guidance replaces the default guidance returned with a withheld result.
	Guidance string `json:"guidance"`
}

func DefaultToolLimits() ToolLimits {
	return ToolLimits{
		MaxToolCalls:       10,
		MaxBatchRequests:   10,
		MaxOutputBytes:     42000,
		MaxTurnOutputBytes: 250000,
		MaxReadsPerTurn:    10,
		OutputLimits: map[string]int{
			"fs_read": 120000,
			"exec":    120000,
		},
	}
}

// MergeToolLimits layers override onto base, field by field. Zero means
// unset and keeps base; a negative override is kept so it can disable a base
// limit. outputLimits maps merge per key.
func MergeToolLimits(base, override ToolLimits) ToolLimits {
	over := func(v int) bool { return v != 0 }
	out := base
	if over(override.MaxToolCalls) {
		out.MaxToolCalls = override.MaxToolCalls
	}
	if over(override.MaxBatchRequests) {
		out.MaxBatchRequests = override.MaxBatchRequests
	}
	if over(override.MaxOutputBytes) {
		out.MaxOutputBytes = override.MaxOutputBytes
	}
	if over(override.MaxTurnOutputBytes) {
		out.MaxTurnOutputBytes = override.MaxTurnOutputBytes
	}
	if over(override.MaxReadsPerTurn) {
		out.MaxReadsPerTurn = override.MaxReadsPerTurn
	}
	if len(override.OutputLimits) > 0 {
		merged := make(map[string]int, len(out.OutputLimits)+len(override.OutputLimits))
		for k, v := range out.OutputLimits {
			merged[k] = v
		}
		for k, v := range override.OutputLimits {
			if over(v) {
				merged[k] = v
			}
		}
		out.OutputLimits = merged
	}
	if override.Guidance != "" {
		out.Guidance = override.Guidance
	}
	return out
}

type SessionDefaults struct {
	Agent         string `json:"agent"`
	Model         string `json:"model"`
	Environ       string `json:"environ"`
	AuthHeader    string `json:"authHeader"`
	AuthEnvVar    string `json:"authEnvVar"`
	SessionHeader string `json:"sessionHeader"`
	// AuthPrefix is prepended to the env var secret in the auth header,
	// e.g. "Bearer " for gateways that require it in the raw value.
	AuthPrefix string            `json:"authPrefix"`
	Headers    map[string]string `json:"headers"`
}

type ProjectConfig struct {
	ContextFiles map[string]ContextFile
}

type ContextFile struct {
	Path     string
	Content  string
	Metadata map[string]any
}

type Preset struct {
	Agent string `json:"agent"`
	Model string `json:"model"`
	Env   string `json:"env"`
	Dir   string `json:"dir"`
}

type Model struct {
	Name          string            `json:"name"`
	Id            string            `json:"id"`
	Provider      string            `json:"provider"`
	BaseURL       string            `json:"baseurl"`
	AuthHeader    string            `json:"authHeader"`
	AuthEnvVar    string            `json:"authEnvVar"`
	SessionHeader string            `json:"sessionHeader"`
	AuthPrefix    string            `json:"authPrefix"`
	Headers       map[string]string `json:"headers"`
}

type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type Toolset struct {
	Name  string `json:"name"`
	Tools []Tool `json:"tools"`
}

type AgentMD struct {
	Path     string         `json:"path"`
	Content  string         `json:"content"`
	Metadata map[string]any `json:"metadata"`
}

type Environ struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`

	// Prompt is environment-specific text exposed to system prompt templates
	// as .env.Prompt. Prompt files decide whether and where to include it.
	Prompt string `json:"prompt,omitempty"`

	Spec      EnvironSpec `json:"spec,omitempty"`
	SpecValue cue.Value   `json:"specValue,omitempty"`
}

type EnvironSpec struct {
	From       string            `json:"from,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	Workdir    string            `json:"workdir,omitempty"`
	Entrypoint []string          `json:"entrypoint,omitempty"`
	Ports      map[string][]int  `json:"ports,omitempty"`
	User       string            `json:"user,omitempty"`
}

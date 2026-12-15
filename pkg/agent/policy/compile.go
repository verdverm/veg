package policy

import (
	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/models"
)

// Truncator is implemented by both local and provider-backed tokenizers.
type Truncator = models.Truncator

// selector holds the compiled limits and guidance for one tool selector.
type selector struct {
	name     string
	limits   config.ToolLimitRule
	guidance config.ToolGuidanceRule
}

type compiledLimits struct {
	limits    config.Limits
	selectors map[string]*selector
}

type compiledGuidance struct {
	guidance  config.Guidance
	selectors map[string]*selector
}

type compiledTrim struct {
	specs map[string]config.TrimSpec // resolved per scope, inherited upward
}

// Policy is the compiled, immutable rule set for one agent: limits,
// permissions, guidance, and trim. Nothing on it changes at runtime.
type Policy struct {
	truncator   Truncator
	limits      compiledLimits
	permissions compiledPermissions
	guidance    compiledGuidance
	trim        compiledTrim
}

// Compile validates and compiles the resolved policy. The truncator may be nil,
// in which case token-based output limits are skipped.
func Compile(c config.Policy, truncator Truncator) (*Policy, error) {
	if err := config.ValidatePolicy(c); err != nil {
		return nil, err
	}
	permissions, err := compilePermissions(c.Permissions)
	if err != nil {
		return nil, err
	}
	p := &Policy{
		truncator:   truncator,
		permissions: permissions,
		limits: compiledLimits{
			limits:    c.Limits,
			selectors: make(map[string]*selector),
		},
		guidance: compiledGuidance{
			guidance:  c.Guidance,
			selectors: make(map[string]*selector),
		},
		trim: compiledTrim{specs: resolveTrim(c.Trim)},
	}
	for name, rule := range c.Limits.Tools.Rules {
		sel := p.limits.selectors[name]
		if sel == nil {
			sel = &selector{name: name}
			p.limits.selectors[name] = sel
		}
		sel.limits = rule
	}
	for name, rule := range c.Guidance.Tools.Rules {
		sel := p.guidance.selectors[name]
		if sel == nil {
			sel = &selector{name: name}
			p.guidance.selectors[name] = sel
		}
		sel.guidance = rule
	}
	return p, nil
}

// resolveTrim propagates each trim spec upward to session, the level every
// scope falls back to.
func resolveTrim(t config.Trim) map[string]config.TrimSpec {
	resolved := make(map[string]config.TrimSpec)
	var inherited *config.TrimSpec
	for _, scope := range []struct {
		name string
		spec *config.TrimSpec
	}{
		{"session", t.Session},
		{"turn", t.Turn},
		{"step", t.Step},
		{"tools", t.Tools},
	} {
		if scope.spec != nil {
			inherited = scope.spec
		}
		if inherited != nil {
			resolved[scope.name] = *inherited
		}
	}
	return resolved
}

// TrimSpec returns the inherited trim spec for a scope, if any.
func (p *Policy) TrimSpec(scope string) (config.TrimSpec, bool) {
	spec, ok := p.trim.specs[scope]
	return spec, ok
}

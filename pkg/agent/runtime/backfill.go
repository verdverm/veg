package runtime

import (
	"fmt"

	"cuelang.org/go/cue"

	"github.com/verdverm/veg/pkg/agent"
	agentconfig "github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/templates"
)

// decodeAgentics decodes every @agentic(...) node into cfg. Unknown kinds are
// an error: a silently dropped "permissions" node would leave an existing
// deny list compiling to no selectors, which allows everything.
func decodeAgentics(cfg *agentconfig.Config, nodes []*agent.Agentic) error {
	policySeen := false
	for _, a := range nodes {
		switch a.Veg.Agentic.Kind {
		case "agent":
			var m agentconfig.Agent
			if err := a.Value.Decode(&m); err != nil {
				return err
			}
			name := m.Name
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Agents[name] = m
		case "provider":
			var m agentconfig.Model
			if err := a.Value.Decode(&m); err != nil {
				return err
			}
			name := m.Provider
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Providers[name] = m
		case "model":
			var m agentconfig.Model
			if err := a.Value.Decode(&m); err != nil {
				return err
			}
			name := m.Name
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Models[name] = m
		case "tool":
			var m agentconfig.Tool
			if err := a.Value.Decode(&m); err != nil {
				return err
			}
			name := m.Name
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Tools[name] = m
		case "environ":
			var m agentconfig.Environ
			if err := a.Value.Decode(&m); err != nil {
				return err
			}
			name := m.Name
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Environs[name] = m
		case "defaults":
			var d agentconfig.SessionDefaults
			if err := a.Value.Decode(&d); err != nil {
				return err
			}
			cfg.Defaults = d
		case "preset":
			var p agentconfig.Preset
			if err := a.Value.Decode(&p); err != nil {
				return err
			}
			name := a.Veg.Agentic.Name
			if name == "" {
				name = a.Veg.Metadata.Name
			}
			cfg.Presets[name] = p
		case "policy":
			// Two policy nodes would silently let the last one win, which is
			// a config mistake rather than an override.
			if policySeen {
				return fmt.Errorf("duplicate @agentic(policy) node: policy is declared once per project, see .veg/policy.cue")
			}
			var p agentconfig.Policy
			if err := a.Value.Decode(&p); err != nil {
				return err
			}
			cfg.Policy = p
			policySeen = true
		case "tokenizer":
			var t agentconfig.TokenizerConfig
			if err := a.Value.Decode(&t); err != nil {
				return err
			}
			cfg.Tokenizer = t
		case "embed":
			// an embed node is a path->content map; any other value would be
			// dropped and take the agent's templates with it.
			if a.Value.IncompleteKind() != cue.StructKind {
				return fmt.Errorf("@agentic(embed) must be a path->content map, got %s", a.Value.IncompleteKind())
			}
			m := make(map[string]string)
			if err := a.Value.Decode(&m); err != nil {
				return err
			}
			for k, v := range m {
				t, err := templates.CreateFromString(k, v, templates.Delims{})
				if err != nil {
					return err
				}
				cfg.Templates[k] = t
			}
		case "limits", "guidance", "permissions":
			return fmt.Errorf("@agentic(%s) was moved under @agentic(policy), see .veg/policy.cue", a.Veg.Agentic.Kind)
		default:
			return fmt.Errorf("unknown @agentic(%q) kind", a.Veg.Agentic.Kind)
		}
	}
	return nil
}

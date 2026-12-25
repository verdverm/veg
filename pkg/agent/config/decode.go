package config

import (
	"fmt"
	"os"
	"path/filepath"

	"cuelang.org/go/cue"

	"github.com/verdverm/veg/pkg/agent"
	"github.com/verdverm/veg/pkg/templates"
)

// DecodeAgentics decodes every @agentic(...) node into cfg. Unknown kinds are
// an error: a silently dropped "permissions" node would leave an existing
// deny list compiling to no selectors, which allows everything.
func DecodeAgentics(cfg *Config, nodes []*agent.Agentic) error {
	for _, a := range nodes {
		switch a.Veg.Agentic.Kind {
		case "agent":
			var m Agent
			if err := a.Value.Decode(&m); err != nil {
				return err
			}
			name := m.Name
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Agents[name] = m
		case "provider":
			var m Model
			if err := a.Value.Decode(&m); err != nil {
				return err
			}
			name := m.Provider
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Providers[name] = m
		case "model":
			var m Model
			if err := a.Value.Decode(&m); err != nil {
				return err
			}
			name := m.Name
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Models[name] = m
		case "tool":
			var m Tool
			if err := a.Value.Decode(&m); err != nil {
				return err
			}
			name := m.Name
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Tools[name] = m
		case "environ":
			var m Environ
			if err := a.Value.Decode(&m); err != nil {
				return err
			}
			name := m.Name
			if name == "" {
				name = a.Veg.Agentic.Name
			}
			cfg.Environs[name] = m
		case "defaults":
			var d SessionDefaults
			if err := a.Value.Decode(&d); err != nil {
				return err
			}
			cfg.Defaults = d
		case "preset":
			var p Preset
			if err := a.Value.Decode(&p); err != nil {
				return err
			}
			name := a.Veg.Agentic.Name
			if name == "" {
				name = a.Veg.Metadata.Name
			}
			cfg.Presets[name] = p
		case "policy":
			var p Policy
			if err := a.Value.Decode(&p); err != nil {
				return err
			}
			cfg.Policy = p
		case "tokenizer":
			var t TokenizerConfig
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

// PrepareTemplates loads instruction templates from cfg.EmbedDir under cwd
// and cross-registers them so templates can reference one another.
func PrepareTemplates(cfg *Config, cwd string) error {
	dir := filepath.Join(cwd, cfg.EmbedDir)
	glob := filepath.Join(dir, "**/*.*")
	cfg.Templates = templates.NewTemplateMap()
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil
	}
	if err := cfg.Templates.ImportFromFolder(glob, dir, templates.Delims{}, nil); err != nil {
		return fmt.Errorf("while loading instruction templates (%s,%s): %w", cwd, cfg.EmbedDir, err)
	}

	for _, T1 := range cfg.Templates {
		for _, T2 := range cfg.Templates {
			if T1.Name == T2.Name {
				continue
			}
			t := T1.T.New(T2.Name)
			if _, err := t.Parse(T2.Source); err != nil {
				return fmt.Errorf("while cross registering templates (%s,%s): %w", T1.Name, T2.Name, err)
			}
		}
	}
	return nil
}

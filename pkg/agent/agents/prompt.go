package agents

import (
	"fmt"
	"sort"
	"strings"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/templates"
)

// RenderSystemPrompt concatenates raw prompt and root project sources, then
// renders the combined template once. The selected environ is passed to the
// template as .env so prompt files decide what to use of it.
func RenderSystemPrompt(cfg *config.Config, agt config.Agent, environ config.Environ) (string, error) {
	source, err := rawPromptSource(cfg, agt)
	if err != nil {
		return "", err
	}

	t, err := templates.CreateFromString(agt.Name+"-system", source, templates.Delims{})
	if err != nil {
		return "", fmt.Errorf("while creating system prompt template for agent %q: %w", agt.Name, err)
	}
	for _, supporting := range cfg.Templates {
		registered := t.T.New(supporting.Name)
		if _, err := registered.Parse(supporting.Source); err != nil {
			return "", fmt.Errorf("while cross registering templates (%s,%s): %w", t.Name, supporting.Name, err)
		}
	}

	data := map[string]any{
		"config": cfg,
		"agent":  agt,
		"env":    environ,
		"policy": config.ResolvePolicy(cfg.Policy, agt.Policy),
	}
	rendered, err := t.Render(data)
	if err != nil {
		return "", fmt.Errorf("while rendering system prompt for agent %q: %w", agt.Name, err)
	}
	return string(rendered), nil
}

func rawPromptSource(cfg *config.Config, agt config.Agent) (string, error) {
	sources := make([]string, 0, len(agt.PromptFiles)+len(agt.Project.ContextFiles))
	for _, name := range agt.PromptFiles {
		t, ok := cfg.Templates[name]
		if !ok {
			return "", fmt.Errorf("prompt file %q is not loaded for agent %q", name, agt.Name)
		}
		sources = append(sources, t.Source)
	}

	rootPaths := make([]string, 0, len(agt.Project.ContextFiles))
	for name := range agt.Project.ContextFiles {
		if !strings.Contains(name, "/") {
			rootPaths = append(rootPaths, name)
		}
	}
	sort.Strings(rootPaths)
	for _, name := range rootPaths {
		sources = append(sources, agt.Project.ContextFiles[name].Content)
	}

	return strings.Join(sources, "\n\n"), nil
}

func projectFiles(contents map[string]string) config.ProjectConfig {
	project := config.ProjectConfig{ContextFiles: make(map[string]config.ContextFile, len(contents))}
	for name, content := range contents {
		project.ContextFiles[name] = config.ContextFile{
			Path:     name,
			Content:  content,
			Metadata: make(map[string]any),
		}
	}
	return project
}

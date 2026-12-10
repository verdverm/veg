package agents

import (
	"fmt"
	"sort"
	"strings"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/templates"
)

// RenderSystemPrompt concatenates raw prompt and root project sources, then
// renders the combined template once. The selected environ, when provided, is
// available to the template as .env and its Prompt is appended after rendering.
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

	env := environ
	if env.Name == "" {
		// fall back to the agent's default environ name
		env.Name = agt.Environ
	}

	data := map[string]any{
		"config": cfg,
		"agent":  agt,
		"env": map[string]any{
			"name":        env.Name,
			"description": env.Description,
		},
	}
	rendered, err := t.Render(data)
	if err != nil {
		return "", fmt.Errorf("while rendering system prompt for agent %q: %w", agt.Name, err)
	}

	prompt := string(rendered)
	if text := strings.TrimSpace(env.Prompt); text != "" {
		prompt = strings.TrimSpace(prompt) + "\n\n" + text
	}
	return prompt, nil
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

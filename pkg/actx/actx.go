package actx

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/verdverm/veg/pkg/actx/agents"
	"github.com/verdverm/veg/pkg/actx/agentsmd"
	"github.com/verdverm/veg/pkg/actx/skills"
	"github.com/verdverm/veg/pkg/cuetils"
)

// Scope resolves the directory and scope used by agent-context commands.
func Scope(global bool) (baseDir string, isGlobal bool, err error) {
	if !global {
		baseDir, err = cuetils.FindModuleAbsPath("")
		if err != nil {
			return "", false, err
		}
	}
	if global || baseDir == "" {
		baseDir, err = os.UserHomeDir()
		return baseDir, true, err
	}
	return baseDir, false, nil
}

func ListAgents(w io.Writer, global bool) error {
	baseDir, isGlobal, err := Scope(global)
	if err != nil {
		return err
	}
	names, err := agents.ListAgents(isGlobal, baseDir)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		_, err = fmt.Fprintln(w, "No agent role definitions found.")
		return err
	}
	for _, name := range names {
		fmt.Fprintf(w, "  %s\n", name)
	}
	return nil
}

func ShowAgent(w io.Writer, name string, global bool) error {
	baseDir, isGlobal, err := Scope(global)
	if err != nil {
		return err
	}
	return writeAgent(w, name, isGlobal, baseDir)
}

func writeAgent(w io.Writer, name string, global bool, baseDir string) error {
	files, err := agents.ShowAgent(name, global, baseDir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(w, "=== %s ===\n%s\n", name, files[name])
	}
	return nil
}

func List(w io.Writer, global bool) error {
	valid, err := agentsmd.ValidNames()
	if err != nil {
		return err
	}
	fmt.Fprintln(w, "AGENTS.md documents:")
	for _, name := range valid {
		fmt.Fprintf(w, "  agentsmd/%s\n", name)
	}

	names, err := skills.ListSkillNames()
	if err != nil {
		return err
	}
	fmt.Fprintln(w, "\nSkills:")
	for _, name := range names {
		fmt.Fprintf(w, "  skills/%s\n", name)
	}

	baseDir, isGlobal, err := Scope(global)
	if err != nil {
		return err
	}
	agentNames, err := agents.ListAgents(isGlobal, baseDir)
	if err != nil {
		return err
	}
	fmt.Fprintln(w, "\nAgent role definitions:")
	if len(agentNames) == 0 {
		fmt.Fprintln(w, "  (none)")
	} else {
		for _, name := range agentNames {
			fmt.Fprintf(w, "  agents/%s\n", name)
		}
	}
	return nil
}

func Show(w io.Writer, name string, global bool) error {
	var matches []string
	valid, err := agentsmd.ValidNames()
	if err != nil {
		return err
	}
	for _, item := range valid {
		if item == name {
			matches = append(matches, "agentsmd/"+item)
		}
	}
	skillNames, err := skills.ListSkillNames()
	if err != nil {
		return err
	}
	for _, item := range skillNames {
		if item == name {
			matches = append(matches, "skills/"+item)
		}
	}
	baseDir, isGlobal, err := Scope(global)
	if err != nil {
		return err
	}
	agentNames, err := agents.ListAgents(isGlobal, baseDir)
	if err != nil {
		return err
	}
	for _, item := range agentNames {
		if item == name {
			matches = append(matches, "agents/"+item)
		}
	}
	if len(matches) > 1 {
		return fmt.Errorf("ambiguous name %q matches: %s\nUse category subcommand to disambiguate", name, strings.Join(matches, ", "))
	}
	if len(matches) == 0 {
		return fmt.Errorf("unknown context item %q", name)
	}
	switch {
	case strings.HasPrefix(matches[0], "agentsmd/"):
		content, err := agentsmd.GetContent(name)
		if err == nil {
			fmt.Fprintln(w, content)
		}
		return err
	case strings.HasPrefix(matches[0], "skills/"):
		content, err := skills.GetSkillContent(name)
		if err == nil {
			fmt.Fprintln(w, content)
		}
		return err
	default:
		return writeAgent(w, name, isGlobal, baseDir)
	}
}

func Status(w io.Writer, global bool) error {
	baseDir, isGlobal, err := Scope(global)
	if err != nil {
		return err
	}
	scopeLabel := "project-local"
	if isGlobal {
		scopeLabel = "global"
	}
	fmt.Fprintf(w, "Scope: %s (%s)\n\n", scopeLabel, baseDir)
	valid, err := agentsmd.ValidNames()
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "AGENTS.md documents:\n  available: %s\n\n", strings.Join(valid, ", "))
	names, err := skills.ListSkillNames()
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "Skills:\n  %d available:\n", len(names))
	for _, name := range names {
		fmt.Fprintf(w, "    %s\n", name)
		for _, harness := range skills.HarnessNames() {
			installed, err := skills.SkillInstalled(baseDir, isGlobal, harness, name)
			if err != nil {
				return err
			}
			path, err := skills.SkillPath(baseDir, isGlobal, harness, name)
			if err != nil {
				return err
			}
			mark := "not installed"
			if installed {
				mark = "installed"
			}
			fmt.Fprintf(w, "      %s:  %s  (%s)\n", harness, mark, path)
		}
	}
	fmt.Fprintln(w, "\nHarness discovery:")
	for _, harness := range skills.HarnessNames() {
		detected, err := skills.CheckHarnessInstalled(baseDir, isGlobal, harness)
		if err != nil {
			return err
		}
		mark := "absent"
		if detected {
			mark = "detected"
		}
		fmt.Fprintf(w, "  %s:  %s\n", harness, mark)
	}
	agentNames, err := agents.ListAgents(isGlobal, baseDir)
	if err != nil {
		return err
	}
	fmt.Fprintln(w, "\nAgent role definitions:")
	if len(agentNames) == 0 {
		fmt.Fprintln(w, "  (none)")
	} else {
		for _, name := range agentNames {
			fmt.Fprintf(w, "  %s\n", name)
		}
	}
	return nil
}

func Install(w io.Writer, global bool, target string) error {
	baseDir, isGlobal, err := Scope(global)
	if err != nil {
		return err
	}
	harnesses, err := harnesses(target)
	if err != nil {
		return err
	}
	for _, harness := range harnesses {
		dest, err := skills.WriteSkillTo(baseDir, isGlobal, harness)
		if err != nil {
			return fmt.Errorf("writing skill for %s: %w", harness, err)
		}
		fmt.Fprintf(w, "  %s: installed to %s\n", harness, dest)
	}
	return nil
}

func Uninstall(w io.Writer, global bool, target string) error {
	baseDir, isGlobal, err := Scope(global)
	if err != nil {
		return err
	}
	harnesses, err := harnesses(target)
	if err != nil {
		return err
	}
	names, err := skills.ListSkillNames()
	if err != nil {
		return err
	}
	for _, harness := range harnesses {
		for _, name := range names {
			path, err := skills.SkillPath(baseDir, isGlobal, harness, name)
			if err != nil {
				return err
			}
			if _, err := os.Stat(path); os.IsNotExist(err) {
				fmt.Fprintf(w, "  %s/%s: already absent (%s)\n", harness, name, path)
				continue
			} else if err != nil {
				return err
			}
			if err := os.RemoveAll(path); err != nil {
				return fmt.Errorf("removing %s: %w", path, err)
			}
			fmt.Fprintf(w, "  Removed: %s\n", path)
		}
	}
	return nil
}

func harnesses(target string) ([]string, error) {
	if target == "" {
		target = "all"
	}
	if target == "all" {
		return skills.HarnessNames(), nil
	}
	for _, harness := range skills.HarnessNames() {
		if harness == target {
			return []string{target}, nil
		}
	}
	return nil, fmt.Errorf("invalid --target %q (valid: claude, codex, opencode, all)", target)
}

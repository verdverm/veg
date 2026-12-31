package cmd

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/agent/cmd/tui"
	"github.com/verdverm/veg/pkg/yagu"
)

func Chat(args []string, rflags flags.RootPflagpole, aflags flags.AgentPflagpole, cflags flags.Agent__ChatPflagpole) error {
	R, AR, _, err := commonStart(args, rflags, aflags, true)
	if err != nil && !errors.Is(err, ErrNoMatches) {
		return err
	}

	// src override: dir, repo ref, or @ref (current repo)
	srcUri := cflags.Src
	if strings.HasPrefix(srcUri, "@") {
		srcUri, err = resolveCurrentRepoSrc(srcUri[1:])
	} else if srcUri != "" {
		srcUri, err = resolveSrc(srcUri)
	}
	if err != nil {
		return err
	}

	opts := &tui.ChatOptions{
		Agent:             cflags.Agent,
		Model:             cflags.Model,
		Env:               cflags.Env,
		Src:               srcUri,
		ParallelToolCalls: cflags.ParallelToolCalls,
	}

	m, err := tui.InitialModel(R, AR, "chat", opts)
	if err != nil {
		return err
	}

	p := tea.NewProgram(m, tea.WithFPS(120))

	// wire the program into the model so background goroutines can request redraws
	m.SetProgram(p)

	if cflags.Sid != "" {
		m.RequestSessionLoad(cflags.Sid)
	} else if err := m.CreateSession(); err != nil {
		return err
	}

	if _, err := p.Run(); err != nil {
		return err
	}

	return nil
}

// resolveSrc maps a --src value to a srcUri while preserving SSH remotes.
func resolveSrc(src string) (string, error) {
	if strings.HasPrefix(src, ".") || strings.HasPrefix(src, "/") || strings.HasPrefix(src, "file://") {
		d, err := filepath.Abs(strings.TrimPrefix(src, "file://"))
		if err != nil {
			return "", err
		}
		return "file://" + d, nil
	}
	return src, nil
}

// resolveCurrentRepoSrc maps @ref to the current project's origin remote.
func resolveCurrentRepoSrc(ref string) (string, error) {
	if !yagu.InGitRepo() {
		return "", fmt.Errorf("@ref shorthand requires being in a git repo")
	}
	b, err := exec.Command("git", "remote", "get-url", "origin").Output()
	if err != nil {
		return "", fmt.Errorf("no origin remote in current repo: %w", err)
	}
	origin := strings.TrimSpace(string(b))
	if ref == "" {
		return origin, nil
	}
	return origin + "#" + ref, nil
}

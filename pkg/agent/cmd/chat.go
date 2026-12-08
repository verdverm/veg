package cmd

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/agent/cmd/tui"
	"github.com/verdverm/veg/pkg/repos/cache"
	"github.com/verdverm/veg/pkg/yagu"
)

func Chat(args []string, rflags flags.RootPflagpole, aflags flags.AgentPflagpole, cflags flags.Agent__ChatPflagpole) error {
	// chat takes no args, it opens a new session with the configured
	// defaults (agent/model/environ) unless overridden by flags.
	// We only prep the runtime, the agent is resolved by SessionCreate
	// from the configured defaults.
	R, AR, err := prepRuntime(nil, rflags)
	if err != nil {
		return err
	}
	AR.BackfillAgentic()

	// src override: a local dir path, a repo ref like
	// github.com/org/repo[@branch|tag|hash|ref], or an @ref shorthand
	// which uses the current repo's origin remote at the given ref
	srcUri := cflags.Src
	if strings.HasPrefix(srcUri, "@") {
		srcUri, err = resolveCurrentRepoSrc(srcUri[1:])
		if err != nil {
			return err
		}
	} else if srcUri != "" {
		srcUri, err = resolveSrc(srcUri)
		if err != nil {
			return err
		}
	}

	// env override: a named environ, empty falls back to the configured default
	envName := cflags.Env

	opts := &tui.ChatOptions{
		Agent: cflags.Agent,
		Model: cflags.Model,
		Env:   envName,
		Src:   srcUri,
	}

	m, err := tui.InitialModel(R, AR, "chat", opts)
	if err != nil {
		return err
	}

	p := tea.NewProgram(m, tea.WithFPS(120))

	// wire the program into the model so background goroutines (agent
	// events) can request redraws via p.Send
	m.SetProgram(p)

	// start the first session with the given defaults/overrides
	if err := m.CreateSession(); err != nil {
		return err
	}

	if _, err := p.Run(); err != nil {
		return err
	}

	return nil
}

// resolveSrc maps a --src value to a srcUri for environ creation.
// Accepted forms:
//
//	a local directory path -> file://<abs-path>
//	github.com/org/repo[@branch|tag|hash|ref] -> file://<cached copy>
func resolveSrc(src string) (string, error) {
	// local directory
	if strings.HasPrefix(src, ".") || strings.HasPrefix(src, "/") || strings.HasPrefix(src, "file://") {
		d, err := filepath.Abs(strings.TrimPrefix(src, "file://"))
		if err != nil {
			return "", err
		}
		return "file://" + d, nil
	}

	// remote ref, strip scheme prefixes we accept
	mod := src
	mod = strings.TrimPrefix(mod, "https://")
	mod = strings.TrimPrefix(mod, "http://")
	mod = strings.TrimSuffix(mod, ".git")

	mod, ver, hasVer := strings.Cut(mod, "@")
	if !hasVer {
		ver = ""
	}

	// fetch into the local repo cache, resolving the ref as needed
	FS, err := cache.Load(mod, ver)
	if err != nil {
		return "", fmt.Errorf("while fetching src %q: %w", src, err)
	}

	// the cache returns an osfs, recover the local directory path
	pf, ok := FS.(interface {
		Root() string
	})
	if !ok {
		return "", fmt.Errorf("could not resolve local path for src %q", src)
	}

	return "file://" + pf.Root(), nil
}

// resolveCurrentRepoSrc maps an @ref shorthand to the current repo as the
// remote: the origin URL is extracted and fetched at the given ref (empty
// ref uses the current branch / HEAD state via the repo cache).
func resolveCurrentRepoSrc(ref string) (string, error) {
	if !yagu.InGitRepo() {
		return "", fmt.Errorf("@ref shorthand requires being in a git repo")
	}

	b, err := exec.Command("git", "remote", "get-url", "origin").Output()
	if err != nil {
		return "", fmt.Errorf("no origin remote in current repo: %w", err)
	}
	origin := strings.TrimSpace(string(b))

	// normalize the origin url to module form: strip schemes and .git
	mod := origin
	mod = strings.TrimPrefix(mod, "https://")
	mod = strings.TrimPrefix(mod, "http://")
	mod = strings.TrimSuffix(mod, ".git")

	return resolveSrc(mod + "@" + ref)
}

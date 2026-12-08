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
	"github.com/verdverm/veg/pkg/repos/cache"
	"github.com/verdverm/veg/pkg/yagu"
)

func Chat(args []string, rflags flags.RootPflagpole, aflags flags.AgentPflagpole, cflags flags.Agent__ChatPflagpole) error {
	R, AR, _, err := commonStart(args, rflags, aflags)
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
		Agent: cflags.Agent,
		Model: cflags.Model,
		Env:   cflags.Env,
		Src:   srcUri,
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

// resolveSrc maps a --src value to a srcUri: local dir -> file://abs-path,
// repo ref -> cached copy. @ref shorthand uses the current repo's origin.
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

// resolveCurrentRepoSrc maps an @ref shorthand to the current repo's
// origin remote at the given ref.
func resolveCurrentRepoSrc(ref string) (string, error) {
	if !yagu.InGitRepo() {
		return "", fmt.Errorf("@ref shorthand requires being in a git repo")
	}

	b, err := exec.Command("git", "remote", "get-url", "origin").Output()
	if err != nil {
		return "", fmt.Errorf("no origin remote in current repo: %w", err)
	}
	origin := strings.TrimSpace(string(b))

	// normalize the origin url to module form
	mod := origin
	if i := strings.Index(mod, "://"); i >= 0 {
		// scheme'd url: strip scheme, optional user@ prefix, .git
		mod = mod[i+3:]
		mod = strings.TrimSuffix(mod, ".git")
		if i := strings.Index(mod, "@"); i >= 0 {
			mod = mod[i+1:]
		}
	} else {
		// scp-style: git@github.com:org/repo.git
		mod = strings.TrimSuffix(mod, ".git")
		mod = strings.TrimPrefix(mod, "git@")
		mod = strings.Replace(mod, ":", "/", 1)
	}

	return resolveSrc(mod + "@" + ref)
}

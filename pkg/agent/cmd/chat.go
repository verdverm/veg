package cmd

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/agent/cmd/tui"
	"github.com/verdverm/veg/pkg/repos/cache"
)

func Chat(args []string, rflags flags.RootPflagpole, aflags flags.AgentPflagpole, cflags flags.Agent__ChatPflagpole) error {
	// hard code the kind here, as we only support one at this point for chat
	aflags.Kind = []string{"agent"}
	R, AR, matches, err := commonStart(args, rflags, aflags)
	if err != nil {
		return err
	}

	if len(matches) != 1 {
		return fmt.Errorf("expected one match as an agent, matched %d of %d", len(matches), len(R.Agentics))
	}

	// resolve the source override: a local dir path, or a repo ref like
	// github.com/org/repo[@branch|tag|hash|ref], which is fetched into the
	// local repo cache and attached as a file:// srcUri
	srcUri := cflags.Src
	if srcUri != "" {
		srcUri, err = resolveSrc(srcUri)
		if err != nil {
			return err
		}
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

package cmd

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/agent/cmd/tui"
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

	m, err := tui.InitialModel(R, AR, "chat")
	if err != nil {
		return err
	}

	p := tea.NewProgram(m, tea.WithAltScreen())

	// wire the program into the model so background goroutines (agent
	// events) can request redraws via p.Send
	m.SetProgram(p)

	if _, err := p.Run(); err != nil {
		return err
	}

	return nil
}

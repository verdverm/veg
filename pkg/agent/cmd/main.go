package cmd

import (
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/agent/cmd/tui"
)

func Main(args []string, rflags flags.RootPflagpole, aflags flags.AgentPflagpole, cflags flags.Agent__ChatPflagpole) error {
	R, AR, _, err := commonStart(args, rflags, aflags, true)
	if err != nil && !errors.Is(err, ErrNoMatches) {
		return err
	}

	// HMMM, maybe we don't need to run this, it's just the server
	//   should also check in on the sqlite database and having two processes try to access it
	//   there will be a server mode if that's all you really want to do (which can serve up any #veg, but also submodules have extra endpoints, like here for dagger backed filesys)
	// run the agentic ~engine~ API server as long as the TUI is running
	// TODO, a way to shut this down cleanly, probably using context?
	// go func() {
	// 	AR.Run()
	// }()

	m, err := tui.InitialModel(R, AR, "list", nil)
	if err != nil {
		return err
	}
	p := tea.NewProgram(m, tea.WithFPS(120))

	// wire the program into the model so background goroutines (agent
	// events) can request redraws via p.Send
	m.SetProgram(p)

	if _, err := p.Run(); err != nil {
		return err
	}

	return nil
}

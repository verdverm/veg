package core

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

// headlessOptions is the standard option set for headless program tests
// (per tui-testing.md): bounded context, no input, captured output,
// deterministic size/profile, no signal handling.
type headlessOptions struct {
	width, height int
	timeout       time.Duration
}

func defaultHeadless() headlessOptions {
	return headlessOptions{width: 80, height: 24, timeout: 5 * time.Second}
}

// runHeadless runs the shell in a headless program and returns the final
// model, the captured output, and whether Run reported success.
func runHeadless(t *testing.T, s *Shell, opts headlessOptions, inject func(p *tea.Program)) (*Shell, *bytes.Buffer) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), opts.timeout)
	defer cancel()

	var out bytes.Buffer
	p := tea.NewProgram(s,
		tea.WithContext(ctx),
		tea.WithInput(nil),
		tea.WithOutput(&out),
		tea.WithWindowSize(opts.width, opts.height),
		tea.WithColorProfile(colorprofile.Ascii),
		tea.WithoutSignalHandler(),
		tea.WithoutCatchPanics(),
	)

	// inject messages before Run: p.Send blocks until the program starts
	if inject != nil {
		go inject(p)
	}

	finalModel, err := p.Run()
	if err != nil {
		t.Fatalf("program run: %v", err)
	}
	final, ok := finalModel.(*Shell)
	if !ok {
		t.Fatalf("final model = %T, want *Shell", finalModel)
	}
	return final, &out
}

// sendSequence builds an injector delivering ordered key presses. It waits
// for navigation to complete before quitting so async commands cannot race
// the terminal shutdown.
func sendSequence(keys ...tea.KeyPressMsg) func(*tea.Program) {
	return func(p *tea.Program) {
		for _, k := range keys {
			p.Send(k)
			if k.String() == "enter" {
				p.Send(afterNavigationMsg{})
			}
		}
		p.Send(tea.Quit())
	}
}

type afterNavigationMsg struct{}

// stripView normalizes a captured View().Content for golden comparison:
// strip ANSI, normalize CRLF.
func stripView(content string) string {
	return ansi.Strip(strings.ReplaceAll(content, "\r\n", "\n"))
}

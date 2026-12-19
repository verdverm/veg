package tui

// newApp builds the same composition Run uses, without running the program, so
// tests drive the shell headlessly.

import (
	"github.com/verdverm/veg/pkg/tui/shell"
)

func newApp(initialRoute string) (*shell.App, error) {
	return shell.New(shell.Options{
		InitialPath: initialRoute,
		Modules:     compose(),
	})
}

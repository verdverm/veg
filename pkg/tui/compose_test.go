package tui

// newApp builds the same composition Run uses, without running the program, so
// tests drive the runtime headlessly.

import (
	"github.com/verdverm/veg/pkg/tui/runtime"
)

func newApp(initialPath string) (*runtime.Runtime, error) {
	return runtime.NewRuntime(runtime.Options{
		InitialPath: initialPath,
		Modules:     compose(),
	})
}

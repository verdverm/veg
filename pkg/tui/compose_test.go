package tui

// newApp builds the same composition Run uses, without running the program, so
// tests drive the runtime headlessly. The core runtime is nil: a model test
// needs no CUE, database, or container engine.

import (
	"github.com/verdverm/veg/pkg/tui/runtime"
)

func newApp(initialPath string, initialArgs map[string]string) (*runtime.Runtime, error) {
	return runtime.NewRuntime(runtime.Options{
		InitialPath: initialPath,
		InitialArgs: initialArgs,
		Modules:     compose(nil),
	})
}

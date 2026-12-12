// Package tui is the composition root for the agent terminal UI. It owns
// the program wiring and exposes the model constructors the CLI commands
// use; every screen lives in ./views, shared dialogs in ./components,
// and domain-free helpers in ./utils.
package tui

import (
	"github.com/verdverm/veg/pkg/agent/cmd/tui/views"
	aruntime "github.com/verdverm/veg/pkg/agent/runtime"
	"github.com/verdverm/veg/pkg/runtime"
)

type (
	// ChatOptions seeds session overrides from the CLI.
	ChatOptions = views.ChatOptions
)

// InitialModel builds the app model for the named view.
func InitialModel(R *runtime.Runtime, AR *aruntime.Runtime, view string, opts *ChatOptions) (*views.Model, error) {
	return views.InitialModel(R, AR, view, opts)
}

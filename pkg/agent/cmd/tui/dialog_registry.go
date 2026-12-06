package tui

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// Dialog is a self-contained modal component. Implementations own their
// keymap, input components, and state, and return commands to communicate
// with the application through ordinary Bubble Tea messages.
type Dialog interface {
	Update(tea.Msg) tea.Cmd
	View() string
	SetSize(width, height int)
}

type DialogContext struct {
	View   string
	IsDark bool
	Help   string
	// currently selected model, so the models dialog can highlight it
	CurrModel string
	// configured models with their fetched upstream metadata, for the
	// models dialog
	Models []modelEntry
	// currently selected agent and configured agents, for the agents dialog
	CurrAgent string
	Agents    []string
	// currently selected environ and configured environs, for the envs dialog
	CurrEnvName string
	Environs    []string
}

type dialogSpec struct {
	id      string
	binding key.Binding
	new     func(DialogContext) Dialog
}

var (
	settingsDialog = &dialogSpec{
		id: "settings",
		binding: key.NewBinding(
			key.WithKeys("ctrl+p"),
			key.WithHelp("ctrl+p", "settings"),
		),
		new: func(DialogContext) Dialog {
			return newMessageDialog("hello from settings")
		},
	}
	modelsDialog = &dialogSpec{
		id: "models",
		binding: key.NewBinding(
			key.WithKeys("ctrl+m"),
			key.WithHelp("ctrl+m", "models"),
		),
		new: func(ctx DialogContext) Dialog {
			return newModelsDialog(ctx.Models, ctx.CurrModel)
		},
	}
	agentsDialog = &dialogSpec{
		id: "agents",
		binding: key.NewBinding(
			key.WithKeys("ctrl+a"),
			key.WithHelp("ctrl+a", "agents"),
		),
		new: func(ctx DialogContext) Dialog {
			return newAgentsDialog(ctx.Agents, ctx.CurrAgent)
		},
	}
	envsDialog = &dialogSpec{
		id: "envs",
		binding: key.NewBinding(
			key.WithKeys("ctrl+e"),
			key.WithHelp("ctrl+e", "envs"),
		),
		new: func(ctx DialogContext) Dialog {
			return newEnvsDialog(ctx.Environs, ctx.CurrEnvName)
		},
	}
	historyDialog = &dialogSpec{
		id: "history",
		binding: key.NewBinding(
			key.WithKeys("ctrl+t"),
			key.WithHelp("ctrl+t", "history"),
		),
		new: func(DialogContext) Dialog {
			return newMessageDialog("hello from history")
		},
	}
	helpDialog = &dialogSpec{
		id: "help",
		binding: key.NewBinding(
			key.WithKeys("ctrl+?"),
			key.WithHelp("ctrl+?", "help"),
		),
		new: func(ctx DialogContext) Dialog {
			return newHelpDialog(ctx.Help)
		},
	}
)

type dialogProvider interface {
	DialogSpecs() []*dialogSpec
}

func dialogSpecsForView(view tea.Model) []*dialogSpec {
	provider, ok := view.(dialogProvider)
	if !ok {
		return nil
	}
	return provider.DialogSpecs()
}

func dialogForKey(specs []*dialogSpec, msg tea.KeyPressMsg) *dialogSpec {
	for _, spec := range specs {
		if key.Matches(msg, spec.binding) {
			return spec
		}
		if spec.id == "help" {
			k := msg.Key()
			question := k.Code == '?' || k.ShiftedCode == '?' || (k.Code == '/' && k.Mod&tea.ModShift != 0)
			if k.Mod&tea.ModCtrl != 0 && question {
				return spec
			}
		}
	}
	return nil
}

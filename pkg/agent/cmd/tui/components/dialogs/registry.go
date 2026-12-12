package dialogs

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
	Name   string
	IsDark bool
	Help   string
	// currently selected model, so the models dialog can highlight it
	CurrModel string
	// configured models with their fetched upstream metadata, for the
	// models dialog
	Models []Entry
	// currently selected agent and configured agents, for the agents dialog
	CurrAgent string
	Agents    []string
	// currently selected environ and configured environs, for the envs dialog
	CurrEnvName string
	Environs    []string
}

type Spec struct {
	ID      string
	Binding key.Binding
	New     func(DialogContext) Dialog
}

var (
	Settings = &Spec{
		ID: "settings",
		Binding: key.NewBinding(
			key.WithKeys("ctrl+p"),
			key.WithHelp("ctrl+p", "settings"),
		),
		New: func(DialogContext) Dialog {
			return NewMessageDialog("hello from settings")
		},
	}
	Models = &Spec{
		ID: "models",
		Binding: key.NewBinding(
			key.WithKeys("ctrl+m"),
			key.WithHelp("ctrl+m", "models"),
		),
		New: func(ctx DialogContext) Dialog {
			return NewModelsDialog(ctx.Models, ctx.CurrModel)
		},
	}
	Agents = &Spec{
		ID: "agents",
		Binding: key.NewBinding(
			key.WithKeys("ctrl+a"),
			key.WithHelp("ctrl+a", "agents"),
		),
		New: func(ctx DialogContext) Dialog {
			return NewAgentsDialog(ctx.Agents, ctx.CurrAgent)
		},
	}
	Envs = &Spec{
		ID: "envs",
		Binding: key.NewBinding(
			key.WithKeys("ctrl+e"),
			key.WithHelp("ctrl+e", "envs"),
		),
		New: func(ctx DialogContext) Dialog {
			return NewEnvsDialog(ctx.Environs, ctx.CurrEnvName)
		},
	}
	History = &Spec{
		ID: "history",
		Binding: key.NewBinding(
			key.WithKeys("ctrl+t"),
			key.WithHelp("ctrl+t", "history"),
		),
		New: func(DialogContext) Dialog {
			return NewMessageDialog("hello from history")
		},
	}
	Help = &Spec{
		ID: "help",
		Binding: key.NewBinding(
			key.WithKeys("ctrl+?"),
			key.WithHelp("ctrl+?", "help"),
		),
		New: func(ctx DialogContext) Dialog {
			return NewHelpDialog(ctx.Help)
		},
	}
)

type Provider interface {
	DialogSpecs() []*Spec
}

func SpecsForView(view tea.Model) []*Spec {
	provider, ok := view.(Provider)
	if !ok {
		return nil
	}
	return provider.DialogSpecs()
}

func ForKey(specs []*Spec, msg tea.KeyPressMsg) *Spec {
	for _, spec := range specs {
		if key.Matches(msg, spec.Binding) {
			return spec
		}
		if spec.ID == "help" {
			k := msg.Key()
			question := k.Code == '?' || k.ShiftedCode == '?' || (k.Code == '/' && k.Mod&tea.ModShift != 0)
			if k.Mod&tea.ModCtrl != 0 && question {
				return spec
			}
		}
	}
	return nil
}

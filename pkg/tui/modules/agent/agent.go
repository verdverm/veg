// Package agent is the mock agent module: a sessions table, a transcript, and
// detail tabs, all behind a narrow Service interface that the tracer bullet
// fills with fixtures and a later phase fills with a real adapter.
//
// It is also the reference for what a module contributes: pages, dialogs,
// commands, help, and status items — registered once at composition time, with
// no shell surgery.
package agent

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/components/dialogs"
	"github.com/verdverm/veg/pkg/tui/core"
)

// Route patterns registered by this module.
const (
	RouteSessions = "agent/sessions"
	RouteChat     = "agent/sessions/:sid/chat"
	RouteInfo     = "agent/sessions/:sid/info"
)

// Dialog IDs contributed by this module.
const (
	DialogAgents   = "agent.agents"
	DialogModels   = "agent.models"
	DialogEnvirons = "agent.envs"
)

// State is the module's own state, shared by its pages, dialogs, and status
// closures through factory closures. The shell never sees it.
type State struct {
	svc Service

	// selected carries session-creation options chosen via the dialogs. Mock
	// behavior: they are remembered and shown, nothing is created.
	selected Selection
}

// Selection is the mock session-creation option set.
type Selection struct {
	Agent   string
	Model   string
	EnvName string
}

func NewState(svc Service) *State { return &State{svc: svc} }

func (s *State) Service() Service     { return s.svc }
func (s *State) Selection() Selection { return s.selected }

// Module builds the agent module over a service.
func Module(svc Service) core.Module {
	st := NewState(svc)

	m := core.NewModule("agent")

	m.AddPage(RouteSessions, "sessions", func(ctx core.PageCtx, params map[string]string) core.Page {
		return newSessionsPage(ctx, st)
	})
	m.AddPage(RouteChat, "chat", func(ctx core.PageCtx, params map[string]string) core.Page {
		return newChatPage(ctx, st, SessionID(params["sid"]))
	})
	m.AddPage(RouteInfo, "session info", func(ctx core.PageCtx, params map[string]string) core.Page {
		return newInfoPage(ctx, st, SessionID(params["sid"]))
	})

	// The picker handlers below are the Select callbacks of their dialogs, and
	// the shell invokes them from its own Update. Assigning st.selected here is
	// therefore inside the ordered update loop, which is the entire reason this
	// shape exists: the earlier version assigned from inside a tea.Cmd, i.e.
	// from a goroutine-shaped callback outside that loop.
	m.AddDialog(dialogs.ListSpec(DialogAgents, "agents",
		key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "agents")),
		svc.Agents, func(name string) tea.Cmd {
			st.selected.Agent = name
			return core.SetStatus("agent: " + name)
		}))
	m.AddDialog(dialogs.ListSpec(DialogModels, "models",
		key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "models")),
		svc.Models, func(name string) tea.Cmd {
			st.selected.Model = name
			return core.SetStatus("model: " + name)
		}))
	m.AddDialog(dialogs.ListSpec(DialogEnvirons, "environs",
		key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "environ")),
		svc.Environs, func(name string) tea.Cmd {
			st.selected.EnvName = name
			return core.SetStatus("environ: " + name)
		}))

	m.AddHelp(core.BindingsSection("Sessions", navBindings...))
	m.AddHelp(core.BindingsSection("Agent selection", selectionBindings...))

	m.AddStatus(core.StatusItem{
		ID:    "agent.selection",
		Order: 10,
		Render: func(t core.Theme) string {
			sel := st.Selection()
			parts := make([]string, 0, 3)
			if sel.Agent != "" {
				parts = append(parts, "agent:"+sel.Agent)
			}
			if sel.Model != "" {
				parts = append(parts, "model:"+sel.Model)
			}
			if sel.EnvName != "" {
				parts = append(parts, "env:"+sel.EnvName)
			}
			if len(parts) == 0 {
				return ""
			}
			return t.Text().Render(strings.Join(parts, " "))
		},
	})

	return m
}

// renderTranscript is shared by the chat and info pages.
func renderTranscript(t core.Theme, width int, msgs []Message) string {
	lines := make([]string, 0, len(msgs)*2)
	for _, msg := range msgs {
		head := roleStyle(t, msg.Role).Render(msg.At + " " + msg.Role)
		if msg.Tool != "" {
			head = roleStyle(t, "tool").Render(msg.At + " tool " + msg.Tool)
		}
		lines = append(lines, head)
		for _, line := range strings.Split(msg.Text, "\n") {
			detail := t.Text()
			if msg.Thinking != "" {
				detail = t.Dim()
			}
			lines = append(lines, "  "+detail.Render(line))
		}
	}
	joined := lipgloss.JoinVertical(lipgloss.Left, lines...)
	if width > 0 {
		joined = lipgloss.NewStyle().Width(width).MaxWidth(width).Render(joined)
	}
	return joined
}

func roleStyle(t core.Theme, role string) lipgloss.Style {
	switch role {
	case "user":
		return t.StatusOK()
	case "tool":
		return t.StatusWarn()
	default:
		return t.Accent()
	}
}

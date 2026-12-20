// Package agent is the mock agent module: a sessions table, a chat history, and
// detail tabs, all behind a narrow Service interface that the tracer bullet
// fills with fixtures and a later phase fills with a real adapter.
//
// It owns the `agent` path prefix. Everything below the prefix — sessions, a
// session id, and a view — is this module's own business; the runtime never
// sees those segments.
//
// It is also the reference for what a module contributes: a path handler,
// dialogs, commands, and help — registered once at composition time, with no
// runtime surgery.
package agent

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/components/dialogs"
	"github.com/verdverm/veg/pkg/tui/core"
)

// Prefix is the path segment this module owns.
const Prefix = "agent"

// Concrete paths served by this module.
const (
	RouteSessions = Prefix + "/sessions"
	RouteList     = Prefix + "/list"
)

// PathChat and PathInfo build the concrete paths for one session.
func PathChat(sid SessionID) string { return RouteSessions + "/" + string(sid) + "/chat" }
func PathInfo(sid SessionID) string { return RouteSessions + "/" + string(sid) + "/info" }

// Dialog IDs contributed by this module.
const (
	DialogAgents   = "agent.agents"
	DialogModels   = "agent.models"
	DialogEnvirons = "agent.envs"
)

// State is the module's own state, shared by its pages and dialogs through
// factory closures. The runtime never sees it.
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

	m := core.NewModule("agent", Prefix)
	m.SetRoute(func(ctx core.PageCtx, rest []string, _ map[string]string) core.Page {
		return handle(ctx, st, rest)
	})

	// The picker handlers below are the Select callbacks of their dialogs, and
	// the runtime invokes them from its own Update. Assigning st.selected here is
	// therefore inside the ordered update loop. That is the entire reason this
	// shape exists: an earlier version assigned from inside a tea.Cmd, i.e.
	// from a goroutine-shaped callback outside that loop.
	m.AddDialog(dialogs.ListSpec(DialogAgents, "agents",
		key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "agents")),
		svc.Agents, func(name string) tea.Cmd {
			st.selected.Agent = name
			return nil
		}))
	m.AddDialog(dialogs.ListSpec(DialogModels, "models",
		key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "models")),
		svc.Models, func(name string) tea.Cmd {
			st.selected.Model = name
			return nil
		}))
	m.AddDialog(dialogs.ListSpec(DialogEnvirons, "environs",
		key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "environ")),
		svc.Environs, func(name string) tea.Cmd {
			st.selected.EnvName = name
			return nil
		}))

	m.AddCommand(core.Command{
		ID:       "navigate:" + RouteSessions,
		Title:    "go to sessions",
		Group:    "navigate",
		Keywords: []string{RouteSessions, "open", "route"},
		Run:      core.GoTo(RouteSessions, nil),
	})

	m.AddCommand(core.Command{
		ID:       "navigate:" + RouteList,
		Title:    "go to agents",
		Group:    "navigate",
		Keywords: []string{RouteList, "agents", "list", "open", "route"},
		Run:      core.GoTo(RouteList, nil),
	})

	m.AddHelp(core.BindingsSection("Sessions", navBindings...))
	m.AddHelp(core.BindingsSection("Agent selection", selectionBindings...))

	return m
}

// handle resolves the path below the `agent` prefix. The rest is the module's
// own vocabulary: ["sessions"], ["list"], or ["sessions", sid, "chat"|"info"].
// Anything else is not served, and the runtime shows the not-found page.
func handle(ctx core.PageCtx, st *State, rest []string) core.Page {
	if len(rest) == 0 {
		return nil
	}
	if rest[0] == "list" && len(rest) == 1 {
		return newListPage(ctx, st)
	}
	if rest[0] != "sessions" {
		return nil
	}
	switch len(rest) {
	case 1:
		return newSessionsPage(ctx, st)
	case 3:
		sid := SessionID(rest[1])
		switch rest[2] {
		case "chat":
			return newChatPage(ctx, st, sid)
		case "info":
			return newInfoPage(ctx, st, sid)
		}
	}
	return nil
}

// renderChatHistory is shared by the chat and info pages.
func renderChatHistory(t core.Theme, width int, msgs []Message) string {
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
		return t.Ok()
	case "tool":
		return t.Warn()
	default:
		return t.Accent()
	}
}

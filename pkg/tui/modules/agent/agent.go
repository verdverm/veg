// Package agent is the mock agent module: a sessions list and a chat history,
// behind a narrow Service interface that the tracer bullet fills with fixtures
// and a later phase fills with a real adapter.
//
// It owns the `agent` path prefix. Everything below the prefix — the sessions
// list and the chat page configured by destination args — is this module's own
// business; the runtime never sees those segments.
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

// RouteList is the session list path this module serves.
const RouteList = Prefix + "/list"

// ArgsSid is the destination argument naming a session. It is an argument, not
// a path segment: chat is a concrete path, and the session it renders is
// configuration the caller supplies.
const ArgsSid = "sid"

// RouteChat is the chat path. It sits beside the list, not under it: a chat
// destination is configured by args, not by nesting under the list.
const RouteChat = Prefix + "/chat"

// PathChat builds the destination for one session's chat.
func PathChat(sid SessionID) core.Destination {
	return core.Destination{Path: RouteChat, Args: map[string]string{ArgsSid: string(sid)}}
}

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
	m.SetRoute(func(ctx core.PageCtx, rest []string, args map[string]string) core.Page {
		return handle(ctx, st, rest, args)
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
		ID:       "agent.sessions.list",
		Title:    "open sessions list",
		Group:    "agent",
		Keywords: []string{"sessions", "list", "agent"},
		Run:      core.GoTo(RouteList, nil),
	})

	m.AddHelp(core.BindingsSection("Sessions", navBindings...))
	m.AddHelp(core.BindingsSection("Agent selection", selectionBindings...))

	return m
}

// handle resolves the path below the `agent` prefix. The rest is the module's
// own vocabulary: ["list"] is the sessions table and ["chat"] is the chat page,
// with the session it renders arriving as the ArgsSid destination argument.
// Anything else is not served, and the runtime shows the not-found page.
func handle(ctx core.PageCtx, st *State, rest []string, args map[string]string) core.Page {
	if len(rest) != 1 {
		return nil
	}
	switch rest[0] {
	case "list":
		return newListPage(ctx, st)
	case "chat":
		return newChatPage(ctx, st, SessionID(args[ArgsSid]))
	}
	return nil
}

// renderChatHistory is shared by the chat page.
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

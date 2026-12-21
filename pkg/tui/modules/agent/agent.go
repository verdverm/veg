// Package agent is the mock agent module. It registers the `agent` path prefix,
// routes to its pages, and contributes the picker dialogs, commands, and help.
//
// The pieces are leaves that never import back up the tree:
//
//	session/      the session data model, Service, and MockStore
//	routes/       the paths this module serves and the chat destination builder
//	pages/list/   the sessions list page
//	pages/chat/   the chat page
//
// Each page takes the context and service it needs directly, so a page is
// usable without the module and the module only wires things together.
package agent

import (
	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/runtime"
	"github.com/verdverm/veg/pkg/tui/components/dialogs"
	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/agent/pages/chat"
	"github.com/verdverm/veg/pkg/tui/modules/agent/pages/list"
	"github.com/verdverm/veg/pkg/tui/modules/agent/routes"
	"github.com/verdverm/veg/pkg/tui/modules/agent/session"
)

// Dialog IDs contributed by this module.
const (
	DialogAgents   = "agent.agents"
	DialogModels   = "agent.models"
	DialogEnvirons = "agent.envs"
)

// Module builds the agent module over the core runtime and a session service.
// The runtime is held for the later real-service phase; the mock store needs
// nothing from it.
func Module(_ *runtime.Runtime, svc session.Service) core.Module {
	// selection is the module's own state: options picked in the dialogs, mocked
	// for now. Pages never see it.
	var selection struct {
		Agent   string
		Model   string
		EnvName string
	}

	m := core.NewModule("agent", routes.Prefix)
	m.SetRoute(func(ctx core.PageCtx, rest []string, args map[string]string) core.Page {
		return handle(ctx, svc, rest, args)
	})

	// The picker handlers below are the Select callbacks of their dialogs, and
	// the runtime invokes them from its own Update. Assigning selection here is
	// therefore inside the ordered update loop. That is the entire reason this
	// shape exists: an earlier version assigned from inside a tea.Cmd, i.e.
	// from a goroutine-shaped callback outside that loop.
	m.AddDialog(dialogs.ListSpec(DialogAgents, "agents", keyAgents,
		svc.Agents, func(name string) tea.Cmd {
			selection.Agent = name
			return nil
		}))
	m.AddDialog(dialogs.ListSpec(DialogModels, "models", keyModels,
		svc.Models, func(name string) tea.Cmd {
			selection.Model = name
			return nil
		}))
	m.AddDialog(dialogs.ListSpec(DialogEnvirons, "environs", keyEnvs,
		svc.Environs, func(name string) tea.Cmd {
			selection.EnvName = name
			return nil
		}))

	m.AddCommand(core.Command{
		ID:       "agent.sessions.list",
		Title:    "open sessions list",
		Group:    "agent",
		Keywords: []string{"sessions", "list", "agent"},
		Run:      core.GoTo(routes.List, nil),
	})

	m.AddHelp(core.BindingsSection("Sessions", list.NavBindings()...))
	m.AddHelp(core.BindingsSection("Agent selection", selectionBindings...))

	return m
}

// handle resolves the path below the `agent` prefix: ["list"] is the sessions
// table and ["chat"] is the chat page, with the session it renders arriving as
// the sid destination argument. Anything else is not served, and the runtime
// shows the not-found page.
func handle(ctx core.PageCtx, svc session.Service, rest []string, args map[string]string) core.Page {
	if len(rest) != 1 {
		return nil
	}
	switch rest[0] {
	case "list":
		return list.New(ctx, svc)
	case "chat":
		return chat.New(ctx, svc, session.SessionID(args[routes.ArgsSid]))
	}
	return nil
}

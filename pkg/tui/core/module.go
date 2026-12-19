package core

import tea "charm.land/bubbletea/v2"

// Module is a feature package's registration bundle: the path prefix it
// answers for, the handler that turns the rest of a path into a page, and the
// dialogs, palette commands, help sections, and status-bar items it contributes.
//
// A module is registered once in the composition root. The runtime strips the
// prefix and hands the module the remaining path segments, so a module is
// ignorant of its own prefix and knows only the vocabulary below it.
type Module interface {
	Name() string
	Prefix() string
	Route(ctx PageCtx, rest []string, args map[string]string) Page
	DialogSpecs() []DialogSpec
	Commands() []Command
	HelpSections() []HelpSection
	StatusItems() []StatusItem
}

// RouteFunc turns the path below a module's prefix into a page. rest is the
// path with the prefix stripped, so "agent/sessions/mock-1/chat" arrives at the
// agent module as ["sessions", "mock-1", "chat"]. args are the destination's
// arguments, copied before they are handed over. Returning nil means the module
// does not serve that path, and the runtime shows the not-found page.
type RouteFunc func(ctx PageCtx, rest []string, args map[string]string) Page

// ModuleDef is the concrete Module that feature packages build with chained Add
// calls and return from their constructor.
type ModuleDef struct {
	name     string
	prefix   string
	route    RouteFunc
	dialogs  []DialogSpec
	commands []Command
	help     []HelpSection
	status   []StatusItem
}

func NewModule(name, prefix string) *ModuleDef {
	return &ModuleDef{name: name, prefix: prefix}
}

func (m *ModuleDef) Name() string   { return m.name }
func (m *ModuleDef) Prefix() string { return m.prefix }

// SetRoute registers the module's path handler.
func (m *ModuleDef) SetRoute(f RouteFunc) *ModuleDef {
	m.route = f
	return m
}

func (m *ModuleDef) AddDialog(spec DialogSpec) *ModuleDef {
	m.dialogs = append(m.dialogs, spec)
	return m
}

func (m *ModuleDef) AddCommand(cmd Command) *ModuleDef {
	m.commands = append(m.commands, cmd)
	return m
}

func (m *ModuleDef) AddHelp(section HelpSection) *ModuleDef {
	m.help = append(m.help, section)
	return m
}

func (m *ModuleDef) AddStatus(item StatusItem) *ModuleDef {
	m.status = append(m.status, item)
	return m
}

// Route implements Module. A module with no handler serves nothing.
func (m *ModuleDef) Route(ctx PageCtx, rest []string, args map[string]string) Page {
	if m.route == nil {
		return nil
	}
	return m.route(ctx, rest, args)
}

func (m *ModuleDef) DialogSpecs() []DialogSpec   { return m.dialogs }
func (m *ModuleDef) Commands() []Command         { return m.commands }
func (m *ModuleDef) HelpSections() []HelpSection { return m.help }
func (m *ModuleDef) StatusItems() []StatusItem   { return m.status }

// StatusItem is a status-bar contribution. Render is a closure over the
// module's own state, so the runtime never reaches into a module for data.
type StatusItem struct {
	ID     string
	Order  int
	Render func(t Theme) string
}

// Command is a palette entry. Run is a command the runtime executes when the
// entry is accepted; navigation entries are made with GoTo.
type Command struct {
	ID       string
	Title    string
	Group    string
	Keywords []string
	Run      tea.Cmd
}

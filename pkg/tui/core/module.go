package core

import tea "charm.land/bubbletea/v2"

// Module is a feature package's registration bundle: pages, dialogs, palette
// commands, help sections, and status-bar items. A module is registered once in
// the composition root; adding a new module never requires shell surgery.
type Module interface {
	Name() string
	Pages() []PageRegistration
	DialogSpecs() []DialogSpec
	Commands() []Command
	HelpSections() []HelpSection
	StatusItems() []StatusItem
}

// PageRegistration pairs a route pattern with its factory and a human title,
// which becomes the auto-generated "go to …" palette entry.
type PageRegistration struct {
	Pattern string
	Title   string
	Factory PageFactory
}

// ModuleDef is the concrete Module that feature packages build with chained Add
// calls and return from their constructor.
type ModuleDef struct {
	name     string
	pages    []PageRegistration
	dialogs  []DialogSpec
	commands []Command
	help     []HelpSection
	status   []StatusItem
}

func NewModule(name string) *ModuleDef {
	return &ModuleDef{name: name}
}

func (m *ModuleDef) Name() string { return m.name }

func (m *ModuleDef) AddPage(pattern, title string, factory PageFactory) *ModuleDef {
	m.pages = append(m.pages, PageRegistration{Pattern: pattern, Title: title, Factory: factory})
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

func (m *ModuleDef) Pages() []PageRegistration   { return m.pages }
func (m *ModuleDef) DialogSpecs() []DialogSpec   { return m.dialogs }
func (m *ModuleDef) Commands() []Command         { return m.commands }
func (m *ModuleDef) HelpSections() []HelpSection { return m.help }
func (m *ModuleDef) StatusItems() []StatusItem   { return m.status }

// StatusItem is a status-bar contribution. Render is a closure over the
// module's own state, so the shell never reaches into a module for data.
type StatusItem struct {
	ID     string
	Order  int
	Render func(t Theme) string
}

// Command is a palette entry. Run is a command the shell executes when the
// entry is accepted; navigation entries are made with GoTo.
type Command struct {
	ID       string
	Title    string
	Group    string
	Keywords []string
	Run      tea.Cmd
}

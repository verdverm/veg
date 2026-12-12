package views

import "charm.land/bubbles/v2/key"

type rootKeymap struct {
	add, quit key.Binding
}

// ShortHelp returns keybindings to be shown in the mini help view. It's part
// of the key.Map interface.
func (k rootKeymap) ShortHelp() []key.Binding {
	return []key.Binding{k.add, k.quit}
}

// FullHelp returns keybindings for the expanded help view. It's part of the
// key.Map interface.
func (k rootKeymap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.add, k.quit}, // first column
	}
}

var rootKeymapDefaults = rootKeymap{
	add: key.NewBinding(
		key.WithKeys("n"),
		key.WithHelp("n", "new"),
	),
	quit: key.NewBinding(
		key.WithKeys("q", "ctrl+d"),
		key.WithHelp("q/ctrl+d", "quit"),
	),
}

type dashKeymap struct {
	nav, down, up, enter key.Binding
}

// ShortHelp returns keybindings to be shown in the mini help view. It's part
// of the key.Map interface.
func (k dashKeymap) ShortHelp() []key.Binding {
	return []key.Binding{k.nav, k.enter}
}

// FullHelp returns keybindings for the expanded help view. It's part of the
// key.Map interface.
func (k dashKeymap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.nav, k.enter}, // first column

	}
}

var dashKeymapDefaults = dashKeymap{
	nav: key.NewBinding(
		key.WithKeys("doesnotexist"),
		key.WithHelp("↓/j ↑/k", "nav"),
	),
	down: key.NewBinding(
		key.WithKeys("down", "j"),
	),
	up: key.NewBinding(
		key.WithKeys("up", "k"),
	),
	enter: key.NewBinding(
		key.WithKeys("enter"),
		key.WithHelp("enter", "select"),
	),
}

type listKeymap struct {
	del, back, info, load, refresh, sort key.Binding
}

// ShortHelp returns keybindings to be shown in the mini help view. It's part
// of the key.Map interface.
func (k listKeymap) ShortHelp() []key.Binding {
	return []key.Binding{k.del, k.info, k.load}
}

// FullHelp returns keybindings for the expanded help view. It's part of the
// key.Map interface.
func (k listKeymap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.del, k.info, k.load}, // first column
		{k.sort, k.refresh, k.back},
	}
}

var sessionsKeymapDefaults = listKeymap{
	back: key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "back"),
	),
	del: key.NewBinding(
		key.WithKeys("D"),
		key.WithHelp("D", "del"),
	),
	info: key.NewBinding(
		key.WithKeys("i"),
		key.WithHelp("i", "info"),
	),
	load: key.NewBinding(
		key.WithKeys("c", "enter"),
		key.WithHelp("c/enter", "chat"),
	),
	refresh: key.NewBinding(
		key.WithKeys("r"),
		key.WithHelp("r", "refresh"),
	),
	sort: key.NewBinding(
		key.WithKeys(">"),
		key.WithHelp(">", "sort"),
	),
}

type infoKeymap struct {
	prev, next, nav, chat, back, copy, block key.Binding
}

// ShortHelp returns keybindings to be shown in the mini help view. It's part
// of the key.Map interface.
func (k infoKeymap) ShortHelp() []key.Binding {
	return []key.Binding{k.nav, k.chat, k.back}
}

// FullHelp returns keybindings for the expanded help view. It's part of the
// key.Map interface.
func (k infoKeymap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.nav, k.chat, k.back}, // first column

	}
}

var infoKeymapDefaults = infoKeymap{
	nav: key.NewBinding(
		key.WithKeys("doesnotexist"),
		key.WithHelp("←/h →/l", "nav"),
	),
	prev: key.NewBinding(
		key.WithKeys("left", "h"),
	),
	next: key.NewBinding(
		key.WithKeys("right", "l"),
	),
	chat: key.NewBinding(
		key.WithKeys("c"),
		key.WithHelp("c", "chat"),
	),
	back: key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "back"),
	),
	copy: key.NewBinding(
		key.WithKeys("ctrl+c"),
		key.WithHelp("ctrl+c", "copy selection"),
	),
	block: key.NewBinding(
		key.WithKeys("v"),
		key.WithHelp("v", "toggle block selection"),
	),
}

type chatKeymap struct {
	back, focus, info, send, interrupt,
	agent, model, environ, open, verbosity, thoughtVerbosity,
	pageUp, pageDown, home, end, copy, block key.Binding
}

// ShortHelp returns keybindings to be shown in the mini help view. It's part
// of the key.Map interface.
func (k chatKeymap) ShortHelp() []key.Binding {
	return []key.Binding{k.send, k.interrupt, k.back}
}

// FullHelp returns keybindings for the expanded help view. It's part of the
// key.Map interface.
func (k chatKeymap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.send, k.interrupt, k.back, k.info, k.focus},
		{k.agent, k.model, k.environ, k.open, k.verbosity, k.thoughtVerbosity},
		{k.pageUp, k.pageDown, k.home, k.end},
	}
}

var chatKeymapDefaults = chatKeymap{
	// navigation
	info: key.NewBinding(
		key.WithKeys("i"),
		key.WithHelp("i", "info"),
	),
	focus: key.NewBinding(
		key.WithKeys("tab", "enter"),
		key.WithHelp("tab/enter", "focus input"),
	),
	back: key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "back"),
	),
	pageUp: key.NewBinding(
		key.WithKeys("ctrl+pgup"),
		key.WithHelp("ctrl+pgup", "previous history page"),
	),
	pageDown: key.NewBinding(
		key.WithKeys("ctrl+pgdown"),
		key.WithHelp("ctrl+pgdown", "next history page"),
	),
	home: key.NewBinding(
		key.WithKeys("ctrl+home"),
		key.WithHelp("ctrl+home", "first message"),
	),
	end: key.NewBinding(
		key.WithKeys("ctrl+end"),
		key.WithHelp("ctrl+end", "latest message"),
	),
	interrupt: key.NewBinding(
		key.WithKeys("ctrl+x"),
		key.WithHelp("ctrl+x", "interrupt agent"),
	),

	// send textarea as input
	send: key.NewBinding(
		key.WithKeys("alt+enter"),
		key.WithHelp("alt+enter", "send msg"),
	),

	// modals or something
	agent: key.NewBinding(
		key.WithKeys("a"),
		key.WithHelp("a", "agent"),
	),
	model: key.NewBinding(
		key.WithKeys("m"),
		key.WithHelp("m", "model"),
	),
	environ: key.NewBinding(
		key.WithKeys("e"),
		key.WithHelp("e", "environ"),
	),
	open: key.NewBinding(
		key.WithKeys("o"),
		key.WithHelp("o", "open"),
	),
	verbosity: key.NewBinding(
		key.WithKeys("ctrl+o"),
		key.WithHelp("ctrl+o", "tool output"),
	),
	thoughtVerbosity: key.NewBinding(
		key.WithKeys("ctrl+shift+t"),
		key.WithHelp("ctrl+T", "thinking and file content"),
	),
	copy: key.NewBinding(
		key.WithKeys("ctrl+c"),
		key.WithHelp("ctrl+c", "copy selection"),
	),
	block: key.NewBinding(
		key.WithKeys("v"),
		key.WithHelp("v", "toggle block selection"),
	),
}

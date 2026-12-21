package core

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Page is the contract every page satisfies. Capabilities (layers, mouse,
// help, dialogs, cursor, focus) are the separate one-method interfaces below,
// discovered by type assertion. Keeping Page this small is deliberate: pages
// opt into rendering and input concerns instead of inheriting a fat interface.
type Page interface {
	tea.Model
	Route() string // concrete path, e.g. "agent/chat"
	Title() string
}

// PageCtx is the narrow context a page receives at construction. Split it by
// capability when it grows; a god-context is the failure mode of this pattern.
type PageCtx struct {
	Theme Theme
}

// Sizeable pages are sized by the runtime in Update, before View. The runtime
// hands the page its slice of the frame — the window minus the topbar — the
// same way core.Dialog.SetSize is called. There is no size message: only
// Charm emits tea.WindowSizeMsg, and the runtime consumes it alone.
type Sizeable interface {
	SetSize(width, height int)
}

// --- optional page capabilities, discovered by the runtime ---

// LayerContributor pages provide their own layer tree, which is what makes
// per-region hit testing possible. Exposing layers this way is an ordinary
// method, not a rival view contract: tea.Model constrains only what View
// returns, and Charm's own v2 clickable example hands layers from component to
// root the same way. The runtime owns the single compositor and flattens the
// whole tree once, at the top; a page never renders itself. Pages that only
// render a string are wrapped in a single full-area layer by the runtime.
type LayerContributor interface {
	Layers() []*lipgloss.Layer
}

// MouseHandler receives pointer events routed by layer ID. relX/relY are
// relative to the hit layer's top-left cell.
type MouseHandler interface {
	HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd
}

// KeyContributor declares the bindings a page or dialog owns. This is how it
// claims a key the runtime also has an alias for (q, ctrl+k, bare arrows): the
// runtime matches declared bindings before its aliases, so a page that scrolls on
// arrows keeps them.
type KeyContributor interface {
	KeyBindings() []key.Binding
}

// DialogContributor pages register dialogs and their keybindings.
type DialogContributor interface {
	DialogSpecs() []DialogSpec
}

// HelpContributor pages contribute structured help sections.
type HelpContributor interface {
	HelpSections() []HelpSection
}

// CommandContributor pages contribute command entries.
type CommandContributor interface {
	Commands() []Command
}

// CursorProvider declares the hardware cursor for the frame, positioned
// relative to one of its own layers. The runtime resolves the absolute offset
// from its known layer tree; Compositor.GetLayer's X/Y are parent-relative and
// are not usable for this.
type CursorProvider interface {
	Cursor() (layerID string, cursor *tea.Cursor)
}

// FocusSuspend lets a page stash and restore which of its components has
// keyboard focus, so a dialog can take input and give it back.
type FocusSuspend interface {
	SuspendFocus() func()
}

// EditorFocused reports whether a text editor currently owns the keyboard. The
// runtime gates global bindings that a bubbles textarea would otherwise steal
// (ctrl+d, ctrl+k, …) on this.
type EditorFocused interface {
	HasFocusedEditor() bool
}

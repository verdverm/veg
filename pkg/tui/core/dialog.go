package core

import (
	"strings"

	"charm.land/bubbletea/v2"
)

// Dialog is a modal overlay. While a dialog is open it consumes all input
// (keys and mouse); the shell handles open/close/toggle via its DialogSpec.
type Dialog interface {
	tea.Model // Init / Update / View
	ID() string
}

// DialogSpec declares a dialog: its toggle key and how to build it. The
// shell opens a dialog from its spec by key; re-pressing the same key closes
// it (the toggle gap fix from the existing dialog manager).
type DialogSpec struct {
	ID  string
	Key string // e.g. "ctrl+?"; "" means openable only programmatically

	// Factory constructs the dialog when it opens; called on open, not at
	// registration, so the dialog sees current shell state via the shell arg.
	Factory func(shell *Shell) Dialog
}

// HelpDialog is the aggregated help overlay: sections contributed by all
// modules plus the active page.
type HelpDialog struct {
	theme    Theme
	sections []HelpSection
}

func NewHelpDialog(shell *Shell) *HelpDialog {
	var sections []HelpSection
	for _, m := range shell.module {
		sections = append(sections, m.HelpSections()...)
	}
	if hc, ok := shell.active.(helpContributor); ok {
		sections = append(sections, hc.HelpSections()...)
	}
	return &HelpDialog{theme: shell.theme, sections: sections}
}

func (d *HelpDialog) ID() string { return "help" }

func (d *HelpDialog) Init() tea.Cmd { return nil }

func (d *HelpDialog) Update(_ tea.Msg) (tea.Model, tea.Cmd) { return d, nil }

func (d *HelpDialog) View() tea.View {
	var b strings.Builder
	b.WriteString(d.theme.Accent().Bold(true).Render("Help") + "\n")
	for _, s := range d.sections {
		b.WriteString("\n" + d.theme.Text().Bold(true).Render(s.Title) + "\n")
		for _, k := range s.Keys {
			b.WriteString("  " + d.theme.Selected().Render(k[0]) + " " + d.theme.Muted().Render(k[1]) + "\n")
		}
	}
	b.WriteString("\n" + d.theme.Muted().Render("esc / same key: close"))
	return tea.NewView(b.String())
}

// RegisterDialog adds a dialog spec to the shell registry (called from
// Module.Routes or the composition root).
func (s *Shell) RegisterDialog(spec DialogSpec) {
	s.dialogs = append(s.dialogs, spec)
	if spec.Key != "" {
		if s.dialogKeyID == nil {
			s.dialogKeyID = map[string]string{}
		}
		s.dialogKeyID[spec.Key] = spec.ID
	}
}

// DialogSpecs returns the registered dialog specs (test convenience).
func (s *Shell) DialogSpecs() []DialogSpec { return s.dialogs }

// OpenDialog opens the dialog with the given ID, closing any open one.
func (s *Shell) OpenDialog(id string) {
	if s.openDialog != nil {
		s.closeDialog()
	}
	for _, spec := range s.dialogs {
		if spec.ID == id {
			if focuser, ok := s.active.(focusSuspender); ok {
				s.restoreFocus = focuser.SuspendFocus()
			}
			s.openDialog = spec.Factory(s)
			return
		}
	}
}

// CloseDialog closes the open dialog and restores page focus, if any.
func (s *Shell) CloseDialog() { s.closeDialog() }

func (s *Shell) closeDialog() {
	s.openDialog = nil
	if s.restoreFocus != nil {
		s.restoreFocus()
		s.restoreFocus = nil
	}
}

// OpenDialogID returns the open dialog's ID or "" (test convenience).
func (s *Shell) OpenDialogID() string {
	if s.openDialog == nil {
		return ""
	}
	return s.openDialog.ID()
}

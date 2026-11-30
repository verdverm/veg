package tui

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type dialogManager struct {
	active       Dialog
	id           string
	restoreFocus func()
}

func (d *dialogManager) open(spec *dialogSpec, ctx DialogContext, restoreFocus func()) {
	if d.active != nil {
		return
	}
	d.id = spec.id
	d.active = spec.new(ctx)
	d.restoreFocus = restoreFocus
}

func (d *dialogManager) close() {
	if d.active == nil {
		return
	}
	d.active = nil
	d.id = ""
	if d.restoreFocus != nil {
		d.restoreFocus()
	}
	d.restoreFocus = nil
}

func (d *dialogManager) update(msg tea.Msg) tea.Cmd {
	if d.active == nil {
		return nil
	}
	return d.active.Update(msg)
}

func (d *dialogManager) render(base string, width, height int) string {
	if d.active == nil {
		return base
	}

	d.active.SetSize(width, height)
	content := d.active.View()
	if content == "" {
		return base
	}

	x := max(0, (width-lipgloss.Width(content))/2)
	y := max(0, (height-lipgloss.Height(content))/2)
	baseLayer := lipgloss.NewLayer(base).Z(0)
	dialogLayer := lipgloss.NewLayer(content).X(x).Y(y).Z(1)
	return lipgloss.NewCompositor(baseLayer, dialogLayer).Render()
}

type closeDialogMsg struct{}

func closeDialog() tea.Cmd {
	return func() tea.Msg {
		return closeDialogMsg{}
	}
}

type dialogFocus interface {
	SuspendFocus() func()
}

func (m *Model) openDialog(spec *dialogSpec) {
	var restoreFocus func()
	if view, ok := m.curr.(dialogFocus); ok {
		restoreFocus = view.SuspendFocus()
	}
	m.dialogs.open(spec, DialogContext{
		View:   m.currName,
		IsDark: m.isDark,
		Help:   m.fullHelpText(),
	}, restoreFocus)
}

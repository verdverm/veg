package tui

import (
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/agent/models"
)

type dialogManager struct {
	active       Dialog
	id           string
	restoreFocus func()
}

const layerDialog = "dialog"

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
	switch msg.(type) {
	case tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseWheelMsg, tea.MouseMotionMsg:
		// consume-only while a dialog is open
		return nil
	}
	return d.active.Update(msg)
}

// layer returns the centered dialog layer, or nil when no dialog is open.
func (d *dialogManager) layer(width, height int) *lipgloss.Layer {
	if d.active == nil {
		return nil
	}

	d.active.SetSize(width, height)
	content := d.active.View()
	if content == "" {
		return nil
	}

	x := max(0, (width-lipgloss.Width(content))/2)
	y := max(0, (height-lipgloss.Height(content))/2)
	return lipgloss.NewLayer(content).ID(layerDialog).X(x).Y(y).Z(1)
}

type selectModelMsg struct {
	name string
}

// applySelectedModel sets the model exactly like the $model command and
// reprices the session.
func (m *Model) applySelectedModel(name string) {
	m.currModel = name
	m.setState("model", m.currModel)
	m.recomputeCosts()
}

type selectNameMsg struct {
	title string // "agent" | "environ", matching the dialog's column title
	name  string
}

// applySelectedName sets the agent or environ exactly like the $agent/$env
// commands.
func (m *Model) applySelectedName(title, name string) {
	switch title {
	case "agent":
		m.currAgent = name
		m.setState("agent", m.currAgent)
	case "environ":
		m.currEnvName = name
		m.setState("envName", m.currEnvName)
	}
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
		View:      m.currName,
		IsDark:    m.isDark,
		Help:      m.fullHelpText(),
		CurrModel: m.currModel,
		Models:    m.modelEntries(),
		CurrAgent: m.currAgent,
		Agents:    m.agentEntries(),
		CurrEnvName: m.currEnvName,
		Environs:    m.environEntries(),
	}, restoreFocus)
}

// agentEntries lists the configured agents, sorted by name, for the
// agents dialog.
func (m *Model) agentEntries() []string {
	if m.AR == nil {
		return nil
	}
	agentic := m.AR.GetAgenticConfig()
	if agentic == nil {
		return nil
	}
	names := make([]string, 0, len(agentic.Agents))
	for name := range agentic.Agents {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// environEntries lists the configured environs, sorted by name, for the
// envs dialog.
func (m *Model) environEntries() []string {
	if m.AR == nil {
		return nil
	}
	agentic := m.AR.GetAgenticConfig()
	if agentic == nil {
		return nil
	}
	names := make([]string, 0, len(agentic.Environs))
	for name := range agentic.Environs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// modelEntries resolves the configured models with their fetched upstream
// metadata, sorted by name, for the models dialog.
func (m *Model) modelEntries() []modelEntry {
	if m.AR == nil {
		return nil
	}
	agentic := m.AR.GetAgenticConfig()
	if agentic == nil || len(agentic.Models) == 0 {
		return nil
	}
	infos := m.AR.GetModelInfos()
	names := make([]string, 0, len(agentic.Models))
	for name := range agentic.Models {
		names = append(names, name)
	}
	sort.Strings(names)
	entries := make([]modelEntry, 0, len(names))
	for _, name := range names {
		mc := agentic.Models[name]
		id := mc.Id
		if id == "" {
			id = name
		}
		base := strings.TrimRight(strings.TrimSpace(mc.BaseURL), "/")
		var info *models.ModelInfo
		if upstream, ok := infos[base]; ok {
			info = upstream[id]
		}
		entries = append(entries, modelEntry{name: name, id: mc.Id, info: info})
	}
	return entries
}

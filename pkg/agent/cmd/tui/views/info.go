package views

import (
	"fmt"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/dialogs"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/utils"
	"maps"
	"sort"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type infoModel struct {
	root   *Model
	keymap infoKeymap

	// model specific
	Tabs      []string
	activeTab int
	viewport  viewport.Model

	// in-app drag selection over the content viewport
	sel utils.Selection
}

const (
	infoLayerTabPrefix = "info.tab."
	infoLayerContent   = "info.content"
)

func initialInfoModel(root *Model) *infoModel {
	width, height := root.subwidth, root.subheight
	tabs := []string{"info", "msgs", "files", "state"}
	vh := height - 6
	vp := viewport.New(viewport.WithWidth(width), viewport.WithHeight(vh))

	return &infoModel{
		root:     root,
		keymap:   infoKeymapDefaults,
		Tabs:     tabs,
		viewport: vp,
	}
}

func (m *infoModel) Init() tea.Cmd {
	return nil
}

func (m *infoModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.viewport.SetHeight(m.root.subheight - 6)
		m.viewport.SetWidth(m.root.subwidth - 2)
		m.renderTab()
	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, m.keymap.block) && (m.sel.Selecting || m.sel.Has()):
			m.sel.ToggleBlock(&m.viewport)
			return m, nil
		case key.Matches(msg, m.keymap.copy):
			if m.sel.Has() {
				return m, m.sel.CopyCmd(&m.viewport)
			}
		case key.Matches(msg, m.keymap.back) && m.sel.Has():
			m.sel.Clear(&m.viewport)
			return m, nil
		case key.Matches(msg, m.keymap.back):
			m.root.clearSession()
			m.root.updateCurrName("list")
			return m, nil
		case key.Matches(msg, m.keymap.chat):
			m.root.updateCurrName("chat")
			m.root.updateRootTitle()
			return m, nil
		case key.Matches(msg, m.keymap.next):
			m.activeTab = min(m.activeTab+1, len(m.Tabs)-1)
			m.renderTab()
			return m, nil
		case key.Matches(msg, m.keymap.prev):
			m.activeTab = max(m.activeTab-1, 0)
			m.renderTab()
			return m, nil

		default:
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
	}

	return m, nil
}

func (m *infoModel) DialogSpecs() []*dialogs.Spec {
	return []*dialogs.Spec{dialogs.Help}
}

func (m *infoModel) Layers() []*lipgloss.Layer {
	var layers []*lipgloss.Layer
	x, tabH := 0, 0
	for i, t := range m.Tabs {
		style := inactiveTabStyle
		if i == m.activeTab {
			style = activeTabStyle
		}
		border, _, _, _, _ := style.GetBorder()
		style = style.Border(border).UnsetBorderBottom()
		rt := style.Render(t)
		layers = append(layers, lipgloss.NewLayer(rt).ID(infoLayerTabPrefix+strconv.Itoa(i)).X(x))
		x += lipgloss.Width(rt)
		tabH = max(tabH, lipgloss.Height(rt))
	}
	body := lipgloss.NewLayer(windowStyle.Render(m.viewport.View())).ID(infoLayerContent).Y(tabH)
	return append(layers, body)
}

func (m *infoModel) HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd {
	if strings.HasPrefix(id, infoLayerTabPrefix) {
		if utils.IsLeftClick(msg) {
			if i, err := strconv.Atoi(strings.TrimPrefix(id, infoLayerTabPrefix)); err == nil && i >= 0 && i < len(m.Tabs) && m.activeTab != i {
				m.activeTab = i
				m.renderTab()
			}
		}
		return nil
	}
	if id == infoLayerContent {
		// The content layer is wrapped in windowStyle (border + padding);
		// subtract its frame to get viewport-relative coordinates.
		fw, fh := windowStyle.GetFrameSize()
		x, y := relX-fw/2, relY-fh/2
		switch msg := msg.(type) {
		case tea.MouseWheelMsg:
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return cmd
		case tea.MouseClickMsg:
			if utils.IsLeftClick(msg) {
				m.sel.Click(&m.viewport, x, y, msg.Mod&tea.ModShift != 0)
			}
		case tea.MouseMotionMsg:
			if msg.Button == tea.MouseLeft {
				m.sel.Drag(&m.viewport, x, y)
			}
		case tea.MouseReleaseMsg:
			if msg.Button == tea.MouseLeft {
				m.sel.Release(&m.viewport)
			}
		}
	}
	return nil
}

func (m *infoModel) HelpText() string {
	return `Session Info
  left/h   previous tab
  right/l  next tab
  c        open chat
  drag             select text
  shift+drag       extend selection
  v with selection toggle block selection
  ctrl+c           copy selection
  esc      back to sessions`
}

func (m *infoModel) View() tea.View {
	return tea.NewView(lipgloss.NewCompositor(m.Layers()...).Render())
}

func (m *infoModel) renderTab() {
	m.sel = utils.Selection{}
	content := "ipsum lorum"
	if m.root.session == nil {
		content = "nil session"
	} else {
		name := m.Tabs[m.activeTab]
		switch name {
		case "info":
			content = m.renderTabInfo()
		case "files":
			content = m.renderTabFiles()
		case "state":
			content = m.renderTabState()
		case "msgs":
			content = m.renderTabMessages()
		}
	}
	m.viewport.SetContent(lipgloss.NewStyle().Width(m.viewport.Width()).Render(content))
	// ws := windowStyle.Width((width - windowStyle.GetHorizontalFrameSize()))
	// return ws.Render(content)
}

const infoFmt = `
id:     %s
title:  %s
events: %d
state:  %d

agent:  %s
model:  %s
envrn:  %s
`

func (m *infoModel) renderTabInfo() string {
	id := m.root.session.ID()
	state := maps.Collect(m.root.session.State().All())
	numEvents := m.root.session.Events().Len()
	numState := len(state)
	title := state["title"]
	agent := state["agent"]
	model := state["model"]
	envName := state["envName"]
	var b strings.Builder
	fmt.Fprintf(&b, strings.TrimSpace(infoFmt), id, title, numEvents, numState, agent, model, envName)
	return b.String()
}

func (m *infoModel) renderTabFiles() string {
	return "session files, tbd..."
}

func (m *infoModel) renderTabState() string {
	state := maps.Collect(m.root.session.State().All())
	pairs := make([]KVPair, 0, len(state))
	for k, v := range state {
		pairs = append(pairs, KVPair{Key: k, Value: v})
	}
	sort.Slice(pairs, func(i, j int) bool {
		return pairs[i].Key < pairs[j].Key
	})

	var b strings.Builder
	for i, p := range pairs {
		fmt.Fprintf(&b, "%-3d%v\n", i, p.Key)
	}
	return b.String()
}

func (m *infoModel) renderTabMessages() string {

	msgs := renderMessages(m.root)
	return strings.Join(msgs, "\n") + "\n\n"
}

type KVPair struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

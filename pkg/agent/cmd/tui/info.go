package tui

import (
	"fmt"
	"maps"
	"sort"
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
}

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
	m.viewport.SetHeight(m.root.subheight - 6)
	m.viewport.SetWidth(m.root.subwidth - 2)

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.renderTab()
	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, m.keymap.back):
			m.root.clearSession()
			m.root.updateCurrName("list")
			cmd := m.root.runTick()
			return m, cmd
		case key.Matches(msg, m.keymap.chat):
			m.root.updateCurrName("chat")
			m.root.updateRootTitle()
			m.root.chat.updateMessagesFromEvents()
			cmd := m.root.runTick()
			return m, cmd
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

func (m *infoModel) DialogSpecs() []*dialogSpec {
	return []*dialogSpec{helpDialog}
}

// mouseZones declares the mouse regions for the session info view: each tab
// is clickable, and the content viewport scrolls with the wheel. Geometry is
// computed from the same rendering calls as View so it stays correct across
// resizes.
func (m *infoModel) mouseZones() []mouseZone {
	// re-render the tab row to get its geometry
	var rendered []string
	for i, t := range m.Tabs {
		style := inactiveTabStyle
		if i == m.activeTab {
			style = activeTabStyle
		}
		border, _, _, _, _ := style.GetBorder()
		style = style.Border(border).UnsetBorderBottom()
		rendered = append(rendered, style.Render(t))
	}
	row := lipgloss.JoinHorizontal(lipgloss.Top, rendered...)
	tabH := lipgloss.Height(row)

	var zones []mouseZone
	x := 0
	for i, rt := range rendered {
		w := lipgloss.Width(rt)
		i := i
		zones = append(zones, mouseZone{
			x: x, y: 1, w: w, h: tabH,
			onClick: func() {
				if m.activeTab != i {
					m.activeTab = i
					m.renderTab()
				}
			},
		})
		x += w
	}

	// the viewport content sits inside the window frame: the tab row starts
	// at screen row 1 (below the root header), then the windowStyle frame
	// (border + padding, symmetric so half the vertical/horizontal frame)
	topFrame := windowStyle.GetVerticalFrameSize() / 2
	leftFrame := windowStyle.GetHorizontalFrameSize() / 2
	z := mouseZone{
		x: leftFrame, y: 1 + tabH + topFrame,
		w: m.viewport.Width(), h: m.viewport.Height(),
		onWheel: func(down bool) tea.Cmd {
			if down {
				m.viewport.ScrollDown(m.viewport.MouseWheelDelta)
			} else {
				m.viewport.ScrollUp(m.viewport.MouseWheelDelta)
			}
			return nil
		},
	}
	zones = append(zones, z)

	return zones
}

func (m *infoModel) HelpText() string {
	return `Session Info
  left/h   previous tab
  right/l  next tab
  c        open chat
  esc      back to sessions`
}

func (m *infoModel) View() tea.View {
	doc := strings.Builder{}

	var renderedTabs []string

	for i, t := range m.Tabs {
		var style lipgloss.Style
		if i == m.activeTab {
			style = activeTabStyle
		} else {
			style = inactiveTabStyle
		}
		border, _, _, _, _ := style.GetBorder()
		// if isFirst && isActive {
		// 	border.BottomLeft = "│"
		// } else if isFirst && !isActive {
		// 	border.BottomLeft = "├"
		// } else if isLast && isActive {
		// 	border.BottomRight = "│"
		// } else if isLast && !isActive {
		// 	border.BottomRight = "┴"
		// }
		style = style.Border(border).UnsetBorderBottom()
		renderedTabs = append(renderedTabs, style.Render(t))
	}

	row := lipgloss.JoinHorizontal(lipgloss.Top, renderedTabs...)
	// fstr := fmt.Sprintf("%%%ds\n", m.width)
	doc.WriteString(row)
	doc.WriteString("\n")
	doc.WriteString(windowStyle.Render(m.viewport.View()))
	return tea.NewView(docStyle.Render(doc.String()))
}

func (m *infoModel) renderTab() {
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

	msgs := renderMessages(m.root.subwidth, m.root.session, m.root.toolVerbosity)
	return strings.Join(msgs, "\n") + "\n\n"
}

type KVPair struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

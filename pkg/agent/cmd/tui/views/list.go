package views

import (
	"fmt"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/dialogs"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/utils"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/common"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
	"github.com/verdverm/veg/pkg/consts"
	"google.golang.org/adk/v2/session"
)

const SESSION_LIST_ID_POS = 4

const (
	listLayerTable = "list.table"
	listLayerInput = "list.input"
)

var baseStyle = lipgloss.NewStyle().
	BorderStyle(lipgloss.NormalBorder()).
	BorderForeground(lipgloss.Color("240"))

type listModel struct {
	root   *Model
	keymap listKeymap

	// model specific
	mode      string
	table     table.Model
	input     textinput.Model
	sorts     []string
	sessions  []session.Session
	summaries map[string]vegsession.SessionSummary
	info      *infoModel
}

func initialSessionsModel(root *Model) *listModel {
	width, height := root.subwidth, root.subheight

	h := height - 9
	mw := width - 3

	t := table.New(
		// table.WithColumns(columns),
		// table.WithRows(rows),
		table.WithFocused(true),
		table.WithHeight(h),
		table.WithWidth(mw),
	)

	s := table.DefaultStyles()
	s.Header = s.Header.
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.Color("240")).
		BorderBottom(true).
		Bold(false)
	s.Selected = s.Selected.
		Foreground(lipgloss.Color("229")).
		Background(lipgloss.Color("57")).
		Bold(false)
	t.SetStyles(s)

	i := textinput.New()

	m := &listModel{
		root:   root,
		keymap: sessionsKeymapDefaults,
		table:  t,
		input:  i,
		sorts:  []string{"update"},
	}

	m.updateSessions()
	m.updateColumns()
	m.updateRows()

	return m
}

func (m *listModel) Init() tea.Cmd { return nil }

func (m *listModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.table.SetHeight(m.root.subheight - 3)
		m.table.SetWidth(m.root.subwidth)
		m.updateColumns()

	case tea.KeyPressMsg:
		// if the input is focused*
		if m.input.Focused() {
			switch {
			// *no-ops, handled in the next switch statement
			case key.Matches(msg, m.keymap.back):
			case key.Matches(msg, m.keymap.load):

			// handle inputs
			default:
				m.input, cmd = m.input.Update(msg)
				return m, cmd
			}
		}

		// if the input is not focused*
		switch {
		case key.Matches(msg, m.keymap.info):
			if len(m.table.Rows()) > 0 {
				m.mode = "info"
				sid := m.table.SelectedRow()[SESSION_LIST_ID_POS]
				m.root.currSid = sid
				cmd = tea.Batch(
					m.root.requestSessionLoad(sid),
					m.root.refreshQueueStateCmd(sid),
				)
				m.root.updateCurrName("info")
				m.root.updateRootTitle()
			}

		case key.Matches(msg, m.keymap.del):
			if len(m.table.Rows()) > 0 {
				sid := m.table.SelectedRow()[SESSION_LIST_ID_POS]
				m.root.delSession(sid)
				err := m.updateSessions()
				if err != nil {
					m.root.err = err
				}
				m.updateRows()
			}

		case key.Matches(msg, m.keymap.sort):
			m.mode = "sort"
			m.input.Focus()

		case key.Matches(msg, m.keymap.refresh):
			err := m.updateSessions()
			if err != nil {
				m.root.err = err
			}
			m.updateRows()

		case key.Matches(msg, m.keymap.back):
			switch m.mode {
			case "sort":
				m.input.Reset()
				m.input.Blur()
				m.mode = ""
			case "info":
				m.mode = ""
				m.root.clearSession()
				m.root.updateCurrName("list")
			}
		case key.Matches(msg, m.keymap.load):
			switch m.mode {
			case "sort":
				in := m.input.Value()
				ins := strings.Fields(in)
				m.sorts = ins
				if len(m.sorts) == 0 {
					m.sorts = []string{"update"}
				}
				m.input.Reset()
				m.input.Blur()
				m.mode = ""
				m.updateRows()

			default:
				if len(m.table.Rows()) > 0 {
					m.root.clearSession()
					sid := m.table.SelectedRow()[SESSION_LIST_ID_POS]
					m.root.currSid = sid
					m.root.updateCurrName("chat")
					cmd = m.root.chat.refresh()
				}
			}
		}
	}

	var tableCmd tea.Cmd
	m.table, tableCmd = m.table.Update(msg)
	return m, tea.Batch(cmd, tableCmd)
}

func (m *listModel) DialogSpecs() []*dialogs.Spec {
	return []*dialogs.Spec{dialogs.Help}
}

func (m *listModel) Layers() []*lipgloss.Layer {
	t := baseStyle.Render(m.table.View()) + "\n"
	tab := lipgloss.NewLayer(t).ID(listLayerTable)
	if m.mode == "sort" {
		in := lipgloss.NewLayer(m.input.View()).ID(listLayerInput)
		return utils.StackLayers(in, tab)
	}
	return []*lipgloss.Layer{tab}
}

func (m *listModel) HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd {
	switch id {
	case listLayerTable:
		// the table has no wheel handler; MoveUp/MoveDown is table navigation
		if wheel, ok := msg.(tea.MouseWheelMsg); ok {
			switch wheel.Button {
			case tea.MouseWheelDown:
				m.table.MoveDown(3)
			case tea.MouseWheelUp:
				m.table.MoveUp(3)
			}
		}

	case listLayerInput:
		if utils.IsLeftClick(msg) {
			return m.input.Focus()
		}
	}
	return nil
}

func (m *listModel) HelpText() string {
	return `Sessions
  up/down  navigate sessions
  c        open chat
  i        session info
  D        delete session
  r        refresh sessions
  >        sort sessions
  enter    apply sort / open chat
  esc      cancel sorting

Application
  n  new session`
}

func (m *listModel) SuspendFocus() func() {
	focused := m.input.Focused()
	m.input.Blur()
	return func() {
		if focused {
			m.input.Focus()
		}
	}
}

func (m *listModel) View() tea.View {
	return tea.NewView(lipgloss.NewCompositor(m.Layers()...).Render())
}

func (m *listModel) updateColumns() {
	cw := (m.root.subwidth - 9) / 3
	columns := []table.Column{
		{Title: "Pos", Width: 3},
		{Title: "Title", Width: cw},
		{Title: "Turns:Events", Width: 11},
		{Title: "Last Update", Width: cw},
		{Title: "ID", Width: cw},
	}
	m.table.SetColumns(columns)
}

func (m *listModel) updateRows() {
	type datum struct {
		title   string
		id      string
		prompts int64
		events  int64
		create  time.Time
		update  time.Time
	}
	data := make([]datum, 0, len(m.sessions))
	for _, s := range m.sessions {
		id := s.ID()

		summary := m.summaries[id]
		tVal, err := s.State().Get("title")
		title := ""
		if err == nil {
			title = tVal.(string)
		}

		d := datum{
			title:   title,
			id:      id,
			prompts: summary.PromptCount,
			events:  summary.EventCount,
			update:  s.LastUpdateTime(),
		}
		data = append(data, d)
	}

	sort.Slice(data, func(i, j int) bool {
		lhs, rhs := data[i], data[j]
		for _, s := range m.sorts {
			s = strings.ToLower(s)
			switch s {
			case "title", "name":
				return lhs.title < rhs.title
			case "-title", "-name":
				return lhs.title > rhs.title
			case "id":
				return lhs.id < rhs.id
			case "-id":
				return lhs.id < rhs.id
			case "prompts", "turns":
				return lhs.prompts < rhs.prompts
			case "-prompts", "-turns":
				return lhs.prompts > rhs.prompts
			case "events":
				return lhs.events < rhs.events
			case "-events":
				return lhs.events > rhs.events
			case "create":
				return lhs.create.After(rhs.create)
			case "-create":
				return lhs.create.Before(rhs.create)
			case "update":
				return lhs.update.After(rhs.update)
			case "-update":
				return lhs.update.Before(rhs.update)
			default:
				fmt.Printf("WARN: unknown sort field %q ignored", s)
				continue
			}
		}
		return false
	})

	rows := make([]table.Row, 0, len(data))
	for i, s := range data {
		name := s.title
		if name == "" {
			name = s.id
		}
		counts := formatTurnEventCounts(int(s.prompts), int(s.events), true)
		lastTime := s.update.Local().Format("Mon, Jan 2, 2006 15:04")
		row := []string{fmt.Sprint(i), name, counts, lastTime, s.id}
		rows = append(rows, row)
	}

	m.table.SetRows(rows)

}

func (m *listModel) updateSessions() error {
	summaries, err := common.SessionListSummaries(m.root.R.Ctx, m.root.AR, consts.VEG_DEFAULT_USER)
	if err != nil {
		return err
	}
	sessions := make([]session.Session, len(summaries))
	summariesByID := make(map[string]vegsession.SessionSummary, len(summaries))
	for i, summary := range summaries {
		sessions[i] = summary.Session
		summariesByID[summary.Session.ID()] = summary
	}
	m.sessions = sessions
	m.summaries = summariesByID
	return nil
}

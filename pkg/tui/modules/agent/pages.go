package agent

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// SessionsPage is the mock session table (lorem data).
type SessionsPage struct {
	theme    core.Theme
	sessions core.SessionsService
	sel      int
	count    int
}

func NewSessionsPage(theme core.Theme, svc core.SessionsService) *SessionsPage {
	return &SessionsPage{theme: theme, sessions: svc}
}

func (p *SessionsPage) Route() string { return "agent.sessions" }
func (p *SessionsPage) Title() string { return "agent sessions" }

func (p *SessionsPage) Init() tea.Cmd { return nil }

func (p *SessionsPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		sessions, _ := p.sessions.List(context.Background())
		p.count = len(sessions)
	case tea.KeyPressMsg:
		switch msg.String() {
		case "down", "j":
			if p.sel < p.count-1 {
				p.sel++
			}
		case "up", "k":
			if p.sel > 0 {
				p.sel--
			}
		case "enter":
			sessions, _ := p.sessions.List(context.Background())
			if p.sel < len(sessions) {
				return p, func() tea.Msg {
					return core.NavigateMsg{Path: fmt.Sprintf("agent/sessions/%s/chat", sessions[p.sel].ID)}
				}
			}
		}
	}
	return p, nil
}

func (p *SessionsPage) View() tea.View {
	sessions, _ := p.sessions.List(context.Background())
	t := p.theme
	var b strings.Builder
	b.WriteString(t.Accent().Bold(true).Render("Sessions") + "\n\n")
	for i, s := range sessions {
		row := fmt.Sprintf("%-8s %-28s %-12s $%.2f %3d turns", s.ID, s.Title, s.Model, s.Cost, s.Turns)
		if i == p.sel {
			row = t.Selected().Width(64).Render(row)
		} else {
			row = t.Muted().Render(row)
		}
		b.WriteString(row + "\n")
	}
	b.WriteString("\n" + t.Muted().Render("\u2191\u2193 select \u00b7 enter chat \u00b7 esc back"))
	return tea.NewView(b.String())
}

// ChatPage is the mock transcript + input (non-submitting).
type ChatPage struct {
	theme core.Theme
	sum   core.SessionSummary
	hist  []string
	draft string
}

func NewChatPage(theme core.Theme, sum core.SessionSummary, hist []string) *ChatPage {
	return &ChatPage{theme: theme, sum: sum, hist: hist}
}

func (p *ChatPage) Route() string { return "agent.chat" }
func (p *ChatPage) Title() string { return "chat " + p.sum.ID }

func (p *ChatPage) Init() tea.Cmd { return nil }

func (p *ChatPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "backspace":
			if d := []rune(p.draft); len(d) > 0 {
				p.draft = string(d[:len(d)-1])
			}
		default:
			if len(msg.Text) > 0 {
				p.draft += msg.Text
			}
		}
	}
	return p, nil
}

func (p *ChatPage) View() tea.View {
	t := p.theme
	var b strings.Builder
	b.WriteString(t.Accent().Bold(true).Render("Chat "+p.sum.ID) + "\n\n")
	for _, m := range p.hist {
		b.WriteString(t.Text().Render("  "+m) + "\n")
	}
	b.WriteString("\n" + t.Muted().Render("input (not submitted): ") + t.Text().Render(p.draft))
	return tea.NewView(b.String())
}

// InfoPage is the mock session detail with lorem tabs.
type InfoPage struct {
	theme core.Theme
	sid   string
	tab   int
}

var infoTabs = []string{"summary", "history", "settings"}

func NewInfoPage(theme core.Theme, sid string) *InfoPage {
	return &InfoPage{theme: theme, sid: sid}
}

func (p *InfoPage) Route() string { return "agent.info" }
func (p *InfoPage) Title() string { return "info " + p.sid }

func (p *InfoPage) Init() tea.Cmd { return nil }

func (p *InfoPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "right":
			if p.tab < len(infoTabs)-1 {
				p.tab++
			}
		case "left":
			if p.tab > 0 {
				p.tab--
			}
		}
	}
	return p, nil
}

func (p *InfoPage) View() tea.View {
	t := p.theme
	var b strings.Builder
	for i, tab := range infoTabs {
		if i == p.tab {
			b.WriteString(t.Selected().Render("["+tab+"]") + " ")
		} else {
			b.WriteString(t.Muted().Render(tab) + " ")
		}
	}
	b.WriteString("\n\n" + t.Muted().Render(core.Lorem()))
	return tea.NewView(b.String())
}

var _ = lipgloss.Height

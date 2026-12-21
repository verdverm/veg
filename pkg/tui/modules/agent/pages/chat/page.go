// Package chat is the agent module's chat page. It depends on the session data
// model and the route vocabulary, never on the module that wires it up.
package chat

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/components/flex"
	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/agent/routes"
	"github.com/verdverm/veg/pkg/tui/modules/agent/session"
)

// Layer IDs for the chat page. The input layer ID is what the runtime's cursor
// math resolves against.
const (
	layerChatHistory = "page.agent.chat.history"
	layerChatInput   = "page.agent.chat.input"
)

// chatPage is a chat history plus a draft textarea. There is no prompt submission
// in this phase: alt+enter only records what the draft would be, which is the
// seam a real submit will occupy.
type chatPage struct {
	theme core.Theme
	svc   session.Service
	sid   session.SessionID

	viewport viewport.Model
	textarea textarea.Model

	snapshot session.SessionSnapshot
	draft    string
	loadErr  error
	notice   string

	width, height int

	// layout owns the page's flex column. Its arranged layers are shared by
	// rendering, pointer hit testing, and the textarea cursor offset.
	layout *flex.Box
}

// New builds the chat page for one session over a session service.
func New(ctx core.PageCtx, svc session.Service, sid session.SessionID) core.Page {
	ta := textarea.New()
	ta.Placeholder = "draft a prompt (submit is not wired in this build)"

	return &chatPage{
		theme:    ctx.Theme,
		svc:      svc,
		sid:      sid,
		viewport: viewport.New(),
		textarea: ta,
	}
}

func (p *chatPage) Route() string { return routes.Chat }
func (p *chatPage) Title() string { return "chat " + string(p.sid) }
func (p *chatPage) Init() tea.Cmd { return p.load() }

// SetTheme implements core.ThemeReceiver. The chat history lives in the viewport
// as rendered content, so it has to be re-rendered rather than just restyled.
func (p *chatPage) SetTheme(t core.Theme) {
	p.theme = t
	p.relayout()
}

func (p *chatPage) load() tea.Cmd {
	sid := p.sid
	return func() tea.Msg {
		snap, err := p.svc.GetSession(sid)
		return chatLoadedMsg{sid: sid, snapshot: snap, err: err}
	}
}

type chatLoadedMsg struct {
	sid      session.SessionID
	snapshot session.SessionSnapshot
	err      error
}

func (p *chatPage) KeyBindings() []key.Binding {
	return []key.Binding{keyBack, keySendDraft}
}

// HasFocusedEditor makes the textarea the owner of the keyboard: the runtime will
// not quit on q, open the command list on ctrl+k, or delete-forward on ctrl+d while
// the draft is focused.
func (p *chatPage) HasFocusedEditor() bool { return p.textarea.Focused() }

// SuspendFocus blurs the draft for the duration of a dialog and restores it.
func (p *chatPage) SuspendFocus() func() {
	focused := p.textarea.Focused()
	if focused {
		p.textarea.Blur()
	}
	return func() {
		if focused {
			p.textarea.Focus()
		}
	}
}

// SetSize implements core.Sizeable. The runtime calls this in Update with the
// page's slice of the frame; tea.WindowSizeMsg never reaches a page.
func (p *chatPage) SetSize(w, h int) {
	p.width = w
	p.height = h
	p.relayout()
}

func (p *chatPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case chatLoadedMsg:
		if msg.sid != p.sid {
			return p, nil
		}
		p.snapshot = msg.snapshot
		p.loadErr = msg.err
		p.relayout()
		return p, nil

	case tea.KeyPressMsg:
		// While the draft owns the keyboard, a plain letter is text: an earlier
		// version matched the letter keys before the textarea, and the draft lost
		// that character and everything typed after it. esc and alt+enter are not
		// characters the editor consumes, so they stay commands in both states.
		switch {
		case key.Matches(msg, keyBack):
			return p, core.GoToDest(core.Destination{Path: routes.List})
		case key.Matches(msg, keySendDraft):
			if p.draft == "" {
				p.notice = "draft is empty (submit is a mock)"
			} else {
				p.notice = "draft captured, not submitted: " + p.draft
			}
			p.relayout()
			return p, nil
		}
	}

	var cmd tea.Cmd
	if p.textarea.Focused() {
		p.textarea, cmd = p.textarea.Update(msg)
		p.draft = p.textarea.Value()
		return p, cmd
	}
	p.viewport, cmd = p.viewport.Update(msg)
	return p, cmd
}

func (p *chatPage) relayout() {
	// Size the input first, then measure what it actually renders: a wrapped
	// draft or a long hint makes the input taller than the fixed constant that
	// used to be subtracted here, and the frame would overflow the window.
	p.textarea.SetWidth(max(1, p.width-4))
	p.textarea.SetHeight(2)
	inputHeight := lipgloss.Height(p.renderInput())
	historyHeight := max(0, p.height-inputHeight)
	p.viewport.SetWidth(max(0, p.width))
	p.viewport.SetHeight(historyHeight)
	p.viewport.SetContent(p.renderBody(max(1, p.width)))

	p.layout = flex.New(flex.DirColumn,
		lipgloss.NewLayer(p.viewport.View()).ID(layerChatHistory),
		lipgloss.NewLayer(p.renderInput()).ID(layerChatInput),
	)
	p.layout.SetSize(p.width, p.height)
	flex.Arrange(p.layout, p.width, p.height)
}

func (p *chatPage) renderBody(width int) string {
	if p.loadErr != nil {
		return p.theme.Err().Render(p.loadErr.Error())
	}
	if len(p.snapshot.Messages) == 0 {
		return p.theme.Dim().Render("no chat history loaded for " + string(p.sid))
	}
	s := p.snapshot.Summary
	return lipgloss.JoinVertical(lipgloss.Left,
		p.theme.Heading().Render(s.Title),
		p.theme.Dim().Render(s.Agent+" · "+s.Model+" · "+s.EnvName),
		"",
		renderChatHistory(p.theme, width, p.snapshot.Messages),
	)
}

func (p *chatPage) Layers() []*lipgloss.Layer {
	if p.layout == nil {
		return nil
	}
	// Content is rebuilt per frame; the positions come from re-arranging the
	// layout at the size relayout recorded.
	p.layout.Children = []any{
		lipgloss.NewLayer(p.viewport.View()).ID(layerChatHistory),
		lipgloss.NewLayer(p.renderInput()).ID(layerChatInput),
	}
	return p.layout.Layers()
}

func (p *chatPage) renderInput() string {
	hint := "alt+enter submit (mock) · esc back"
	if p.notice != "" {
		hint = p.notice
	}
	body := lipgloss.JoinVertical(lipgloss.Left,
		p.textarea.View(),
		p.theme.Dim().Render(hint),
	)
	return p.theme.Border().
		Width(max(1, p.width-2)).
		Padding(0, 1).
		Render(body)
}

// Cursor declares the textarea's cursor relative to the input layer; the runtime
// adds that layer's absolute position.
//
// Both bubbles editors default to a virtual cursor, and Cursor() returns nil in
// that mode: the caret is drawn into the content rather than positioned as a
// hardware cursor. That is a deliberate Charm approach and the current contract
// of this page — nothing here asks the runtime for a hardware cursor. If a later
// phase calls SetVirtualCursor(false), these positions are also wrong as they
// stand: the offset returned here is relative to the layer content, and would
// have to add the border and padding of renderInput on top of the borderless
// textarea position. TestChatVirtualCursorIsTheContract pins which of the two
// this is.
func (p *chatPage) Cursor() (string, *tea.Cursor) {
	if !p.textarea.Focused() {
		return "", nil
	}
	return layerChatInput, p.textarea.Cursor()
}

func (p *chatPage) HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd {
	var cmd tea.Cmd
	switch id {
	case layerChatInput:
		if core.IsLeftClick(msg) {
			p.textarea.Focus()
		}
		p.textarea, cmd = p.textarea.Update(msg)
		return cmd
	case layerChatHistory:
		p.viewport, cmd = p.viewport.Update(msg)
		return cmd
	}
	return nil
}

// View is deliberately side-effect free: the runtime renders this page through
// Layers(), and sizing lives in relayout, which Update drives. Re-laying out
// here would mean View mutated state on every frame.
func (p *chatPage) View() tea.View {
	return tea.NewView("")
}

// renderChatHistory renders the message list as styled lines.
func renderChatHistory(t core.Theme, width int, msgs []session.Message) string {
	lines := make([]string, 0, len(msgs)*2)
	for _, msg := range msgs {
		head := roleStyle(t, msg.Role).Render(msg.At + " " + msg.Role)
		if msg.Tool != "" {
			head = roleStyle(t, "tool").Render(msg.At + " tool " + msg.Tool)
		}
		lines = append(lines, head)
		for _, line := range strings.Split(msg.Text, "\n") {
			detail := t.Text()
			if msg.Thinking != "" {
				detail = t.Dim()
			}
			lines = append(lines, "  "+detail.Render(line))
		}
	}
	joined := lipgloss.JoinVertical(lipgloss.Left, lines...)
	if width > 0 {
		joined = lipgloss.NewStyle().Width(width).MaxWidth(width).Render(joined)
	}
	return joined
}

func roleStyle(t core.Theme, role string) lipgloss.Style {
	switch role {
	case "user":
		return t.Ok()
	case "tool":
		return t.Warn()
	default:
		return t.Accent()
	}
}

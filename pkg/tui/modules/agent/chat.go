package agent

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// Layer IDs for the chat page. The input layer ID is what the shell's cursor
// math resolves against.
const (
	layerChatTranscript = "page.agent.chat.transcript"
	layerChatInput      = "page.agent.chat.input"
)

var keySendDraft = key.NewBinding(
	key.WithKeys("alt+enter"),
	key.WithHelp("alt+enter", "submit draft (mock)"),
)

// chatPage is a transcript plus a draft textarea. There is no prompt submission
// in this phase: alt+enter only reports to the status line, which is the seam a
// real submit will occupy.
type chatPage struct {
	theme core.Theme
	state *State
	sid   SessionID

	viewport viewport.Model
	textarea textarea.Model

	snapshot SessionSnapshot
	draft    string

	width, height int
}

func newChatPage(ctx core.PageCtx, st *State, sid SessionID) core.Page {
	ta := textarea.New()
	ta.Placeholder = "draft a prompt (submit is not wired in this build)"

	return &chatPage{
		theme:    ctx.Theme,
		state:    st,
		sid:      sid,
		viewport: viewport.New(),
		textarea: ta,
	}
}

func (p *chatPage) Route() string { return RouteChat }
func (p *chatPage) Title() string { return "chat " + string(p.sid) }
func (p *chatPage) Init() tea.Cmd { return p.load() }

// SetTheme implements core.ThemeReceiver. The transcript lives in the viewport
// as rendered content, so it has to be re-rendered rather than just restyled.
func (p *chatPage) SetTheme(t core.Theme) {
	p.theme = t
	p.relayout()
}

func (p *chatPage) load() tea.Cmd {
	sid := p.sid
	return func() tea.Msg {
		snap, err := p.state.Service().GetSession(sid)
		if err != nil {
			return core.ErrMsg{Err: err}
		}
		return chatLoadedMsg{sid: sid, snapshot: snap}
	}
}

type chatLoadedMsg struct {
	sid      SessionID
	snapshot SessionSnapshot
}

func (p *chatPage) KeyBindings() []key.Binding {
	return []key.Binding{keyBack, keyInfo, keyAgents, keyModels, keyEnvs, keySendDraft}
}

// HasFocusedEditor makes the textarea the owner of the keyboard: the shell will
// not quit on q, open the palette on ctrl+k, or delete-forward on ctrl+d while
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

func (p *chatPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width = msg.Width
		p.height = msg.Height
		p.relayout()
		return p, nil

	case chatLoadedMsg:
		if msg.sid != p.sid {
			return p, nil
		}
		p.snapshot = msg.snapshot
		p.relayout()
		return p, nil

	case tea.KeyPressMsg:
		// While the draft owns the keyboard, a plain letter is text. keyInfo is
		// "i", so matching it first made typing the letter i navigate to the info
		// page — the draft lost that character and everything typed after it.
		// esc and alt+enter are not characters the editor consumes, so they
		// stay commands in both states.
		switch {
		case key.Matches(msg, keyBack):
			return p, core.GoTo(RouteSessions, nil)
		case key.Matches(msg, keyInfo) && !p.textarea.Focused():
			return p, core.GoTo(RouteInfo, map[string]string{"sid": string(p.sid)})
		case key.Matches(msg, keySendDraft):
			if p.draft == "" {
				return p, core.SetStatus("draft is empty (submit is a mock)")
			}
			return p, core.SetStatus("draft captured, not submitted: " + p.draft)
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
	const inputH = 5

	bodyH := max(1, p.height-inputH)
	p.viewport.SetWidth(p.width)
	p.viewport.SetHeight(bodyH)
	p.viewport.SetContent(p.renderBody(max(1, p.width)))

	p.textarea.SetWidth(max(1, p.width-4))
	p.textarea.SetHeight(2)
}

func (p *chatPage) renderBody(width int) string {
	if len(p.snapshot.Messages) == 0 {
		return p.theme.Dim().Render("no transcript loaded for " + string(p.sid))
	}
	s := p.snapshot.Summary
	return lipgloss.JoinVertical(lipgloss.Left,
		p.theme.Heading().Render(s.Title),
		p.theme.Dim().Render(s.Agent+" · "+s.Model+" · "+s.EnvName),
		"",
		renderTranscript(p.theme, width, p.snapshot.Messages),
	)
}

func (p *chatPage) Layers() []*lipgloss.Layer {
	return []*lipgloss.Layer{
		lipgloss.NewLayer(p.viewport.View()).ID(layerChatTranscript),
		lipgloss.NewLayer(p.renderInput()).ID(layerChatInput),
	}
}

func (p *chatPage) renderInput() string {
	body := lipgloss.JoinVertical(lipgloss.Left,
		p.textarea.View(),
		p.theme.Dim().Render("alt+enter submit (mock) · esc back · i info"),
	)
	return p.theme.Border().
		Width(max(1, p.width-2)).
		Padding(0, 1).
		Render(body)
}

// Cursor declares the textarea's cursor relative to the input layer; the shell
// adds that layer's absolute position.
//
// Both bubbles editors default to a virtual cursor, and Cursor() returns nil in
// that mode: the caret is drawn into the content rather than positioned as a
// hardware cursor. That is a deliberate Charm approach and the current contract
// of this page — nothing here asks the shell for a hardware cursor. If a later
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
	case layerChatTranscript:
		p.viewport, cmd = p.viewport.Update(msg)
		return cmd
	}
	return nil
}

// View is deliberately side-effect free: the shell renders this page through
// Layers(), and sizing lives in relayout, which Update drives. Re-laying out
// here would mean View mutated state on every frame.
func (p *chatPage) View() tea.View {
	return tea.NewView("")
}

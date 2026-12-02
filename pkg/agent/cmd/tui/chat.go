package tui

import (
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"
	"cuelang.org/go/cue"
	"github.com/verdverm/veg/pkg/agent/config"
)

type chatModel struct {
	root   *Model
	keymap chatKeymap

	// model specific
	chatStyle  lipgloss.Style
	viewport   viewport.Model
	textarea   textarea.Model
	userStyle  lipgloss.Style
	agentStyle lipgloss.Style
	funcStyle  lipgloss.Style
	markglam   *glamour.TermRenderer
	chatStatus string

	// current session activity (env setup, context loading, ...), separate
	// from chat message streaming. Shown as a status line above the input.
	activity string
}

const CHAT_HEIGHT_TRIM_LENGTH = 6
const CHAT_INPUT_HEIGHT = 8

func initialChatModel(root *Model) *chatModel {
	width, height := root.subwidth, root.subheight
	ta := textarea.New()
	ta.Placeholder = "Send a message..."
	ta.Focus()

	ta.Prompt = "┃ "
	ta.CharLimit = 8192

	ta.SetWidth(width)
	ta.SetHeight(CHAT_INPUT_HEIGHT)

	taStyles := textarea.DefaultStyles(root.isDark)
	// Remove cursor line styling.
	taStyles.Focused.CursorLine = lipgloss.NewStyle()
	ta.SetStyles(taStyles)

	ta.ShowLineNumbers = false
	vh := height - ta.Height() - CHAT_HEIGHT_TRIM_LENGTH

	vp := viewport.New(viewport.WithWidth(width), viewport.WithHeight(vh))
	vp.SetContent(`Welcome to the chat room!
Type a message and press Enter to send.`)
	vp.MouseWheelDelta = 3

	// ta.KeyMap.InsertNewline.SetEnabled(false)

	glam, _ := glamour.NewTermRenderer(
		glamour.WithStylePath("dark"),
		glamour.WithWordWrap(width),
	)

	return &chatModel{
		chatStyle:  lipgloss.NewStyle().BorderTopForeground(lipgloss.Color("4")).BorderTop(true),
		root:       root,
		keymap:     chatKeymapDefaults,
		textarea:   ta,
		viewport:   vp,
		userStyle:  lipgloss.NewStyle().Foreground(lipgloss.Color("4")),
		agentStyle: lipgloss.NewStyle().Foreground(lipgloss.Color("2")),
		funcStyle:  lipgloss.NewStyle().Foreground(lipgloss.Color("3")),
		markglam:   glam,
	}
}

func (m *chatModel) mouseZone() mouseZone {
	// ONE hitbox covering the whole chat content area (screen rows below the
	// header). Row routing happens inside the handlers, from live component
	// sizes: the message viewport starts at screen row 1 and is
	// m.viewport.Height() rows tall; the textarea occupies the bottom
	// textarea.Height() rows; the status lines in between match neither and
	// are ignored. These sizes are re-set from root.subheight on every
	// Update and the hitbox is rebuilt in View, so resizes are picked up
	// before any new mouse event arrives.
	return mouseZone{
		x: 0, y: 1, w: m.root.subwidth, h: m.root.subheight - 1,
		onWheel: m.routeWheel,
		onClick: m.routeClick,
	}
}

// routeWheel sends the wheel to the region under the pointer: message
// viewport, input textarea, or nothing (status lines).
func (m *chatModel) routeWheel(down bool, x, y int) tea.Cmd {
	vpTop, vpBot := m.viewportRows()
	taTop := m.root.subheight - m.textarea.Height()
	switch {
	case y >= vpTop && y < vpBot:
		return m.scrollViewport(down)
	case y >= taTop:
		// the textarea has no wheel support of its own; its viewport is
		// unexported in bubbles, so wheel scrolling is synthesized as up/down
		// keypresses, which reposition the cursor and scroll the input.
		code := tea.KeyUp
		if down {
			code = tea.KeyDown
		}
		m.textarea.Update(tea.KeyPressMsg{Code: code})
	}
	return nil
}

// routeClick moves focus to the region under the pointer: clicking the
// messages blurs the input, clicking the input focuses it. Status lines are
// ignored.
func (m *chatModel) routeClick(x, y int) {
	vpTop, vpBot := m.viewportRows()
	taTop := m.root.subheight - m.textarea.Height()
	switch {
	case y >= vpTop && y < vpBot:
		m.textarea.Blur()
	case y >= taTop:
		m.textarea.Focus()
	}
}

// viewportRows returns the exclusive screen-row range of the message
// viewport: row 0 is the root header, the viewport starts at row 1.
func (m *chatModel) viewportRows() (top, bot int) {
	return 1, 1 + m.viewport.Height()
}

func (m *chatModel) scrollViewport(down bool) tea.Cmd {
	if down {
		m.viewport.ScrollDown(m.viewport.MouseWheelDelta)
	} else {
		m.viewport.ScrollUp(m.viewport.MouseWheelDelta)
	}
	return nil
}

func (m *chatModel) Init() tea.Cmd {
	return textarea.Blink
}

func (m *chatModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var (
		tiCmd tea.Cmd
		vpCmd tea.Cmd
	)

	m.viewport.SetHeight(m.root.subheight - m.textarea.Height() - CHAT_HEIGHT_TRIM_LENGTH)
	m.viewport.SetWidth(m.root.subwidth)
	m.textarea.SetWidth(m.root.subwidth)

	if m.textarea.Focused() {
		m.textarea, tiCmd = m.textarea.Update(msg)
	} else {
		m.viewport, vpCmd = m.viewport.Update(msg)
	}

	glam, _ := glamour.NewTermRenderer(
		glamour.WithStylePath("dark"),
		glamour.WithWordWrap(m.viewport.Width()),
	)
	m.markglam = glam

	if m.root.session != nil {
		m.root.updateRootTitle()
		m.updateMessagesFromEvents()
	}

	switch msg := msg.(type) {
	case redrawMsg:
		// an agent event arrived (sent by the event goroutine). Reload the
		// session and re-render here, on the UI thread, so the new message
		// shows up without a resize or tick.
		if m.root.session != nil {
			err := m.root.loadSession(m.root.currSid)
			if err != nil {
				m.root.err = err
				return m, nil
			}
			m.updateMessagesFromEvents()
			m.updateChatStatus()
			m.viewport.GotoBottom()

			// surface any errors from the agent turn
			if sess := m.root.asession; sess != nil {
				select {
				case err := <-sess.ErrorChan:
					m.root.err = err
				default:
				}
			}
		}
		return m, nil

	case activityMsg:
		// session activity update (env setup, context loading, ...), shown
		// as a status line. Separate from redrawMsg/chat streaming: this
		// never touches the message viewport.
		if msg.Err != nil {
			m.activity = activityErrStyle.Render("✗ " + msg.Message + ": " + msg.Err.Error())
		} else if msg.Done {
			m.activity = ""
		} else {
			m.activity = activityStyle.Render("… " + msg.Message)
		}
		return m, nil

	case sendResultMsg:
		// the async send finished. Surface errors, store the session, and
		// start the event listener goroutine here, once, on the UI thread.
		if msg.err != nil {
			m.root.err = msg.err
			m.root.msg = ""
			return m, nil
		}
		m.root.asession = msg.sess
		m.root.msg = ""

		// listen for agent events, request a redraw on each one.
		// the actual session reload + render happens in the
		// redrawMsg handler below, on the UI thread.
		go func() {
			sess := m.root.asession
			for range sess.EventChan {
				m.root.sendRedraw()
			}
		}()

		// The turn started, refresh to show the user message. Return a command
		// instead of calling Program.Send from this update handler: Send blocks
		// until the event loop receives, which deadlocks the handler itself.
		return m, func() tea.Msg { return redrawMsg{} }

	case tea.KeyPressMsg:
		// m.root.msg = msg.String()
		switch {
		case key.Matches(msg, m.keymap.interrupt):
			if m.root.asession != nil && m.root.asession.StopFunc != nil {
				m.root.asession.StopFunc()
				m.root.msg = "agent interrupt requested"
				m.activity = ""
				m.textarea.Focus()
			}
			return m, nil

		case key.Matches(msg, m.keymap.verbosity):
			m.root.toolVerbosity = m.root.toolVerbosity.next()
			m.updateMessagesFromEvents()
			m.updateChatStatus()
			return m, nil

		case key.Matches(msg, m.keymap.info):
			if !m.textarea.Focused() {
				m.root.updateCurrName("info")
			}

		case key.Matches(msg, m.keymap.back):
			if m.textarea.Focused() {
				m.textarea.Blur()
			} else {
				m.root.clearSession()
				m.root.updateCurrName("list")
			}
		case key.Matches(msg, m.keymap.send):
			if m.textarea.Focused() {
				content := m.textarea.Value()
				lines := strings.Split(content, "\n")

				// ignore empty input
				if strings.TrimSpace(content) == "" {
					return m, nil
				}

				// look at first char and make a call
				fchar := lines[0][:1]
				switch fchar {

				// handle command parts
				case "$": // internal command
					for l, line := range lines {
						line = strings.TrimSpace(line)
						if line == "" {
							continue
						}
						parts := strings.Fields(line)
						fpart := parts[0][1:]
						switch fpart {
						case "agent":
							if len(parts) == 1 {
								m.root.currAgent = ""
							} else {
								m.root.currAgent = parts[1]
							}
							m.root.setState("agent", m.root.currAgent)
						case "model":
							if len(parts) == 1 {
								m.root.currModel = ""
							} else {
								m.root.currModel = parts[1]
							}
							m.root.setState("model", m.root.currModel)
						case "env":
							if len(parts) == 1 {
								m.root.currEnv = ""
							} else {
								m.root.currEnv = parts[1]
							}
							m.root.setState("envName", m.root.currEnv)
						case "dir":
							if len(parts) == 1 {
								m.root.currDir = ""
							} else {
								pd := parts[1]

								if strings.HasPrefix(pd, ".") || strings.HasPrefix(pd, "/") {
									d, err := filepath.Abs(pd)
									if err != nil {
										m.root.err = err
										return m, nil
									}
									m.root.currDir = "file://" + d
								}
								if strings.HasPrefix(pd, "https://") {
									m.root.currDir = pd
								}
							}

						case "preset":
							preset := "default"
							if len(parts) == 2 {
								preset = parts[1]
							}
							if preset == "clear" {
								m.root.currAgent = ""
								m.root.currModel = ""
								m.root.currEnv = ""
								m.root.currDir = ""
							}

							var v cue.Value
							for _, ag := range m.root.R.Agentics {
								if ag.Veg.Agentic.Kind == "preset" && ag.Veg.Metadata.Name == preset {
									v = ag.Value
									break
								}
							}
							if !v.Exists() {
								m.root.err = fmt.Errorf("unknown preset %q", preset)
								return m, nil
							}
							var p config.Preset
							v.Decode(&p)
							m.root.currAgent = p.Agent
							m.root.currModel = p.Model
							m.root.currEnv = p.Env
							m.root.setState("agent", m.root.currAgent)
							m.root.setState("model", m.root.currModel)
							m.root.setState("envName", m.root.currEnv)
							if strings.HasPrefix(p.Dir, ".") || strings.HasPrefix(p.Dir, "/") {
								d, err := filepath.Abs(p.Dir)
								if err != nil {
									m.root.err = err
									return m, nil
								}
								m.root.currDir = "file://" + d
							}
							if strings.HasPrefix(p.Dir, "https://") {
								m.root.currDir = p.Dir
							}

						// start new session
						case "chat":
							if len(parts) == 2 {
								m.root.currTitle = parts[1]
							}
							if err := m.root.createSession(); err != nil {
								m.root.err = err
								return m, nil
							}

						// modify state
						case "state":

						default:
							// user error
							m.root.err = fmt.Errorf("unknown command %q on line %d", fpart, l)
							return m, nil

						}
					}
					m.root.msg = "success!"
					m.updateChatStatus()
					m.textarea.Reset()
					return m, nil

				case "!": // run command, !! to add a layer

				// skills & such
				case "/":

				// chat message
				default:
					if m.root.session != nil {

						// sending first message, async: SessionChat blocks
						// (lazy environ setup, LLM turn), never call it on
						// the UI thread. The result comes back as a
						// sendResultMsg, handled below.
						m.root.msg = lines[0]
						sendCmd := m.root.sendMessage(content)

						// try to get the UI to refresh
						m.textarea.Blur()

						m.textarea.Reset()

						return m, sendCmd
					} else {
						m.root.err = fmt.Errorf("no session, use $chat [title]")
					}

				}

			} else {
				if !m.textarea.Focused() {
					m.textarea.Focus()
				}
			}
		case key.Matches(msg, m.keymap.focus):
			m.textarea.Focus()
		}

	// We handle errors just like any other message
	case errMsg:
		m.root.err = msg
		return m, nil
	}

	return m, tea.Batch(tiCmd, vpCmd)
}

func (m *chatModel) View() tea.View {
	if m.textarea.Focused() {
		m.textarea.Prompt = m.agentStyle.Render("┃ ")
	} else {
		m.textarea.Prompt = "┃ "
	}

	s := fmt.Sprintf(
		"%s\n\n%s\n%s\n%s\n%s",
		m.viewport.View(),
		fmt.Sprintln(m.root.msg),
		m.activity,
		m.chatStatus,
		m.textarea.View(),
	)

	ws := m.chatStyle.Width((m.root.subwidth - windowStyle.GetHorizontalFrameSize()))
	return tea.NewView(ws.Render(s))
}

func (m *chatModel) DialogSpecs() []*dialogSpec {
	return []*dialogSpec{settingsDialog, modelsDialog, agentsDialog, historyDialog, helpDialog}
}

func (m *chatModel) HelpText() string {
	return `Chat
  alt+enter  send message
  ctrl+x     interrupt agent and cancel requests
  enter      focus input
  esc        back / blur input
  i          session info
  ctrl+o     cycle tool output: compact / preview / full

Commands
  $chat [title]       create a session
  $agent [name]       set the agent
  $model [name]       set the model
  $env [name]         set the environment
  $dir [path]         set the source directory
  $preset [name]      apply a preset

Dialogs
  ctrl+p  settings
  ctrl+m  models
  ctrl+a  agents
  ctrl+t  history

Application
  n  new session`
}

func (m *chatModel) SuspendFocus() func() {
	focused := m.textarea.Focused()
	m.textarea.Blur()
	return func() {
		if focused {
			m.textarea.Focus()
		}
	}
}

func (m *chatModel) applyTheme(isDark bool) {
	styles := textarea.DefaultStyles(isDark)
	styles.Focused.CursorLine = lipgloss.NewStyle()
	m.textarea.SetStyles(styles)
}

func (m *chatModel) refresh() {
	m.root.loadSession(m.root.currSid)
	m.root.updateRootTitle()
	m.updateChatStatus()
	m.updateMessagesFromEvents()
	m.viewport.GotoBottom()
}

func (m *chatModel) updateChatStatus() {
	// if m.root.session == nil {
	// 	m.chatStatus = "nil session"
	// 	return
	// }

	var title, agent, model, envName, dirName string
	state := make(map[string]any)

	if m.root.session != nil {
		id := m.root.session.ID()
		state = maps.Collect(m.root.session.State().All())
		if t, ok := state["title"]; ok {
			title = t.(string)
		} else {
			title = id
		}
	} else {
		title = "no session"
	}

	// prefer local, then state
	if m.root.currAgent != "" {
		agent = m.root.currAgent
	} else {
		if a, ok := state["agent"]; ok {
			agent = a.(string)
		}
	}

	if m.root.currModel != "" {
		model = m.root.currModel
	} else {
		if m, ok := state["model"]; ok {
			model = m.(string)
		}
	}

	if m.root.currEnv != "" {
		envName = m.root.currEnv
	} else {
		if e, ok := state["envName"]; ok {
			envName = e.(string)
		}
	}

	if m.root.currDir != "" {
		dirName = m.root.currDir
	} else {
		// this is probably wrong
		if v, ok := state["initEnv"]; ok {
			vm := v.(map[string]any)
			if vd, ok := vm["srcUri"]; ok {
				dirName = vd.(string)
			}
		}
	}

	title = lipgloss.NewStyle().Foreground(lipgloss.Color("5")).Render(title)
	agent = lipgloss.NewStyle().Foreground(lipgloss.Color("4")).Render(agent)
	model = lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Render(model)
	envName = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Render(envName)
	dirName = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Render(dirName)

	m.chatStatus = lipgloss.JoinHorizontal(lipgloss.Top, " ", title, " | ", agent, " | ", model, " | ", envName, " | ", dirName) + "\n"
}

func (m *chatModel) updateMessagesFromEvents() {
	if m.root.session == nil {
		m.viewport.SetContent("")
		return
	}
	messages := renderMessages(m.root.subwidth, m.root.session, m.root.toolVerbosity)
	content := strings.Join(messages, "\n") + "\n\n\n\n"
	m.viewport.SetContent(lipgloss.NewStyle().Width(m.viewport.Width()).Render(content))
}

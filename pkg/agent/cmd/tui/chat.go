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

const (
	CHAT_INPUT_MIN_HEIGHT = 1
	CHAT_INPUT_MAX_HEIGHT = 10
)

const (
	chatLayerMessages = "chat.messages"
	chatLayerStatus   = "chat.status"
	chatLayerError    = "chat.error"
	chatLayerInput    = "chat.input"
	chatLayerInfo     = "chat.info"
)

func initialChatModel(root *Model) *chatModel {
	width, height := root.subwidth, root.subheight
	ta := textarea.New()
	ta.Placeholder = "Send a message..."
	ta.Focus()

	ta.Prompt = "┃ "

	ta.SetWidth(width)
	ta.MinHeight = CHAT_INPUT_MIN_HEIGHT
	ta.MaxHeight = CHAT_INPUT_MAX_HEIGHT
	ta.DynamicHeight = true
	ta.SetHeight(CHAT_INPUT_MIN_HEIGHT)

	taStyles := textarea.DefaultStyles(root.isDark)
	// Remove cursor line styling.
	taStyles.Focused.CursorLine = lipgloss.NewStyle()
	ta.SetStyles(taStyles)

	ta.ShowLineNumbers = false
	vh := height - ta.Height()

	vp := viewport.New(viewport.WithWidth(width), viewport.WithHeight(vh))
	vp.SetContent(`Welcome to the chat room!
Type a message and press Enter to send.`)

	// the hardware cursor is surfaced by root.View via tea.View.Cursor
	ta.SetVirtualCursor(false)

	// ta.KeyMap.InsertNewline.SetEnabled(false)

	glam, _ := glamour.NewTermRenderer(
		glamour.WithStylePath("dark"),
		glamour.WithWordWrap(width),
	)

	return &chatModel{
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

func (m *chatModel) Layers() []*lipgloss.Layer {
	if m.textarea.Focused() {
		m.textarea.Prompt = m.agentStyle.Render("┃ ")
	} else {
		m.textarea.Prompt = "┃ "
	}

	m.resizeViewport()

	layers := []*lipgloss.Layer{
		lipgloss.NewLayer(m.viewport.View()).ID(chatLayerMessages),
	}
	if status := m.statusText(); status != "" {
		layers = append(layers, lipgloss.NewLayer(status).ID(chatLayerStatus))
	}
	if m.root.err != nil {
		err := activityErrStyle.Render(m.root.err.Error())
		layers = append(layers, lipgloss.NewLayer(err).ID(chatLayerError))
	}
	layers = append(layers, lipgloss.NewLayer(m.textarea.View()).ID(chatLayerInput))
	if m.chatStatus != "" {
		layers = append(layers, lipgloss.NewLayer(m.chatStatus).ID(chatLayerInfo))
	}
	return stackLayers(layers...)
}

func (m *chatModel) HandleMouse(id string, msg tea.MouseMsg) tea.Cmd {
	switch id {
	case chatLayerMessages:
		switch msg := msg.(type) {
		case tea.MouseWheelMsg:
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return cmd
		case tea.MouseClickMsg:
			if isLeftClick(msg) {
				m.textarea.Blur()
			}
		}

	case chatLayerInput:
		switch msg := msg.(type) {
		case tea.MouseWheelMsg:
			var cmd tea.Cmd
			m.textarea, cmd = m.textarea.Update(msg)
			return cmd
		case tea.MouseClickMsg:
			if isLeftClick(msg) {
				return m.textarea.Focus()
			}
		}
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

	endpointKey := false
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		endpointKey = key.Matches(keyMsg, m.keymap.home) || key.Matches(keyMsg, m.keymap.end)
	}
	if !endpointKey {
		if m.textarea.Focused() {
			m.textarea, tiCmd = m.textarea.Update(msg)
		} else {
			m.viewport, vpCmd = m.viewport.Update(msg)
		}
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
	case tea.WindowSizeMsg:
		m.resizeViewport()
		m.viewport.SetWidth(m.root.subwidth)
		m.textarea.SetWidth(m.root.subwidth)

	case redrawMsg:
		m.root.refreshQueueState()
		// an agent event arrived (sent by the event goroutine). Reload the
		// session and re-render here, on the UI thread, so the new message
		// shows up without a resize or tick.
		if m.root.session != nil {
			err := m.root.loadSession(m.root.currSid)
			if err != nil {
				m.root.err = err
				return m, nil
			}
			atBottom := m.viewport.AtBottom()
			m.updateMessagesFromEvents()
			m.updateChatStatus()
			if atBottom {
				m.viewport.GotoBottom()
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
		// The durable enqueue completed. Runtime subscriptions deliver
		// execution events independently of this submission result.
		if msg.err != nil {
			m.root.err = msg.err
			m.root.msg = ""
			return m, nil
		}
		m.root.asession = msg.sess
		m.root.msg = "prompt queued"
		if msg.sess.LastPrompt != nil {
			m.root.msg = "prompt queued: " + msg.sess.LastPrompt.ID
		}
		m.root.refreshQueueState()

		// The turn started, refresh to show the user message. Return a command
		// instead of calling Program.Send from this update handler: Send blocks
		// until the event loop receives, which deadlocks the handler itself.
		return m, func() tea.Msg { return redrawMsg{} }

	case tea.KeyPressMsg:
		// m.root.msg = msg.String()
		switch {
		case key.Matches(msg, m.keymap.interrupt):
			if m.root.currSid != "" {
				if err := m.root.AR.InterruptPrompt(m.root.currSid); err != nil {
					m.root.err = err
				} else {
					m.root.msg = "agent interrupt requested"
				}
				m.activity = ""
				m.textarea.Focus()
			}
			return m, nil

		case key.Matches(msg, m.keymap.verbosity):
			m.root.toolVerbosity = m.root.toolVerbosity.next()
			m.updateMessagesFromEvents()
			m.updateChatStatus()
			return m, nil

		case key.Matches(msg, m.keymap.thoughtVerbosity):
			m.root.thoughtVerbosity = m.root.thoughtVerbosity.next()
			m.updateMessagesFromEvents()
			m.updateChatStatus()
			return m, nil

		case key.Matches(msg, m.keymap.home):
			m.viewport.GotoTop()
			return m, nil

		case key.Matches(msg, m.keymap.end):
			m.viewport.GotoBottom()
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
	return tea.NewView(lipgloss.NewCompositor(m.Layers()...).Render())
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
  home       scroll to first message
  end        scroll to latest message
  i          session info
  ctrl+o     cycle tool output: compact / preview / full
  ctrl+T     cycle thinking and file content: line / preview / full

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

	queue := fmt.Sprintf("queued:%d", m.root.queueCount)
	if m.root.activePromptID != "" {
		queue += " active:" + m.root.activePromptID
	}
	m.chatStatus = lipgloss.JoinHorizontal(lipgloss.Top, " ", title, " | ", agent, " | ", model, " | ", envName, " | ", dirName, " | ", queue)
}

func (m *chatModel) statusText() string {
	parts := make([]string, 0, 2)
	if m.root.msg != "" {
		parts = append(parts, m.root.msg)
	}
	if m.activity != "" {
		parts = append(parts, m.activity)
	}
	return strings.Join(parts, " | ")
}

func (m *chatModel) resizeViewport() {
	height := m.root.subheight - m.textarea.Height()
	if status := m.statusText(); status != "" {
		height -= lipgloss.Height(status)
	}
	if m.root.err != nil {
		height--
	}
	if m.chatStatus != "" {
		height -= lipgloss.Height(m.chatStatus)
	}
	m.viewport.SetHeight(max(0, height))
}

func (m *chatModel) updateMessagesFromEvents() {
	if m.root.session == nil {
		m.viewport.SetContent("")
		return
	}
	messages := renderMessages(m.root)
	content := strings.Join(messages, "\n") + "\n\n\n\n"
	m.viewport.SetContent(lipgloss.NewStyle().Width(m.viewport.Width()).Render(content))
}

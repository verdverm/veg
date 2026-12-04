package tui

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"cuelang.org/go/cue"
	"github.com/verdverm/veg/pkg/agent/config"
	"google.golang.org/genai"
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
	chatStatus string

	// current session activity (env setup, context loading, ...), separate
	// from chat message streaming. Shown as a status line above the input.
	activity string
}

const (
	CHAT_INPUT_MIN_HEIGHT = 1
	CHAT_INPUT_MAX_HEIGHT = 10
)

// nerd font glyphs for the chat info area
const (
	iconFolder = ""
	iconGit    = ""
	iconTitle  = ""
	iconCheck  = ""
	iconGauge  = ""
	iconAgent  = ""
	iconUp     = ""
	iconDown   = ""
	iconDB     = ""
	iconCost   = ""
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

	return &chatModel{
		root:       root,
		keymap:     chatKeymapDefaults,
		textarea:   ta,
		viewport:   vp,
		userStyle:  lipgloss.NewStyle().Foreground(lipgloss.Color("4")),
		agentStyle: lipgloss.NewStyle().Foreground(lipgloss.Color("2")),
		funcStyle:  lipgloss.NewStyle().Foreground(lipgloss.Color("3")),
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
	layers = append(layers, lipgloss.NewLayer(inputStyle.Render(m.textarea.View())).ID(chatLayerInput))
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

	historyKey := false
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		historyKey = key.Matches(keyMsg, m.keymap.pageUp) ||
			key.Matches(keyMsg, m.keymap.pageDown) ||
			key.Matches(keyMsg, m.keymap.home) ||
			key.Matches(keyMsg, m.keymap.end)
	}
	if !historyKey {
		if m.textarea.Focused() {
			m.textarea, tiCmd = m.textarea.Update(msg)
		} else {
			m.viewport, vpCmd = m.viewport.Update(msg)
		}
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resizeViewport()
		m.viewport.SetWidth(m.root.subwidth)
		m.textarea.SetWidth(m.root.subwidth)
		m.updateMessagesFromEvents()

	case TickMsg:
		if m.root.sessionProcessing() {
			m.updateProcessing()
		}

	case activityMsg:
		// session activity update (env setup, context loading, ...), shown
		// as a status line. Separate from sessionUpdatesMsg streaming: this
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

		// Reconcile the persisted user message and queue asynchronously. Agent
		// deltas continue to arrive through the coalesced session subscription.
		return m, tea.Batch(
			m.root.requestSessionLoad(m.root.currSid),
			m.root.refreshQueueStateCmd(m.root.currSid),
		)

	case tea.KeyPressMsg:
		// m.root.msg = msg.String()
		switch {
		case key.Matches(msg, m.keymap.interrupt):
			if m.root.currSid != "" {
				if err := m.root.AR.InterruptPrompt(m.root.currSid); err != nil {
					m.root.err = err
				} else {
					m.root.msg = ""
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

		case key.Matches(msg, m.keymap.pageUp):
			m.viewport.PageUp()
			return m, nil

		case key.Matches(msg, m.keymap.pageDown):
			m.viewport.PageDown()
			return m, nil

		case key.Matches(msg, m.keymap.home):
			m.viewport.GotoTop()
			return m, nil

		case key.Matches(msg, m.keymap.end):
			m.viewport.GotoBottom()
			return m, nil

		case !m.textarea.Focused() && msg.String() == "home":
			m.viewport.GotoTop()
			return m, nil

		case !m.textarea.Focused() && msg.String() == "end":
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
						m.root.err = nil

						// sending first message, async: SessionChat blocks
						// (lazy environ setup, LLM turn), never call it on
						// the UI thread. The result comes back as a
						// sendResultMsg, handled below.
						m.root.msg = lines[0]
						sendCmd := m.root.sendMessage(content)

						m.textarea.Reset()
						m.viewport.GotoBottom()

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
  tab/enter  focus input
  esc        back / blur input
  ctrl+pgup/pgdown  scroll history by page
  ctrl+home/end     scroll to first/latest message
  pgup/pgdown       page focused component
  home/end          move within focused component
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

func (m *chatModel) refresh() tea.Cmd {
	m.root.updateRootTitle()
	m.updateChatStatus()
	m.viewport.GotoBottom()
	return tea.Batch(
		m.root.requestSessionLoad(m.root.currSid),
		m.root.refreshQueueStateCmd(m.root.currSid),
	)
}

func (m *chatModel) updateChatStatus() {
	// if m.root.session == nil {
	// 	m.chatStatus = "nil session"
	// 	return
	// }

	var model string
	state := make(map[string]any)

	var title string
	if m.root.session != nil {
		state = maps.Collect(m.root.session.State().All())
		if t, ok := state["title"]; ok && t.(string) != "" {
			title = t.(string)
		} else {
			title = "no title"
		}
	} else {
		title = "no session"
	}

	// prefer local, then state
	if m.root.currModel != "" {
		model = m.root.currModel
	} else {
		if m, ok := state["model"]; ok {
			model = m.(string)
		}
	}

	// prefer local, then state
	var envName string
	if m.root.currEnv != "" {
		envName = m.root.currEnv
	} else {
		if e, ok := state["envName"]; ok {
			envName = e.(string)
		}
	}
	var agent string
	if m.root.currAgent != "" {
		agent = m.root.currAgent
	} else {
		if a, ok := state["agent"]; ok {
			agent = a.(string)
		}
	}

	src := m.root.currDir
	if src == "" {
		// this is probably wrong
		if v, ok := state["initEnv"]; ok {
			vm := v.(map[string]any)
			if vd, ok := vm["srcUri"]; ok {
				src = vd.(string)
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		prefix := "file://" + home
		if strings.HasPrefix(src, prefix) {
			src = "~" + strings.TrimPrefix(src, prefix)
		}
	}

	var usage *genai.GenerateContentResponseUsageMetadata
	for _, evt := range m.root.chatEvents() {
		if evt.UsageMetadata != nil {
			usage = evt.UsageMetadata
		}
	}

	phStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	ph := phStyle.Render

	// Defaults for info that is not yet available.
	gitInfo := ph("<git-info>")
	percentUsed := "?"
	maxContext := "?"

	events := m.root.chatEvents()
	shortStatus := "new"
	statusMarker := ""
	if len(events) > 0 {
		shortStatus = "done"
		statusMarker = iconCheck
	}
	if m.root.sessionProcessing() {
		shortStatus = "running"
		statusMarker = m.root.processingMarker()
	}

	counter := "0.0s"
	if len(events) > 0 {
		if start := previousUserPrompt(events, len(events)); start >= 0 {
			end := events[len(events)-1].Timestamp
			if m.root.sessionProcessing() {
				end = time.Now().UTC()
			}
			counter = fmtDuration(end.Sub(events[start].Timestamp))
		}
	}

	var currContext string
	var usageInfo string
	if usage != nil {
		total := usage.TotalTokenCount
		currContext = fmtTokens(total)
		cacheRead := usage.CachedContentTokenCount
		unCached := usage.PromptTokenCount - cacheRead
		rate := 0.0
		if usage.PromptTokenCount > 0 {
			rate = float64(cacheRead) / float64(usage.PromptTokenCount) * 100
		}
		usageInfo = fmt.Sprintf("%s (U %s + R %s) | %s | %.1f%% | ",
			fmtTokens(usage.PromptTokenCount),
			fmtTokens(unCached),
			fmtTokens(cacheRead),
			fmtTokens(usage.CandidatesTokenCount),
			rate,
		) + "$" + ph("0.000")
	} else {
		currContext = "0"
		usageInfo = "0 (U 0 + R 0) | 0 | 0.0% | $" + ph("0.000")
	}

	envName = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Render(iconFolder + " " + envName)
	src = lipgloss.NewStyle().Foreground(lipgloss.Color("4")).Render(src)
	title = lipgloss.NewStyle().Foreground(lipgloss.Color("5")).Render(iconTitle + " " + title)
	model = lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Render(model)
	agent = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Render(iconAgent + " " + agent)
	gitInfo = ph(iconGit + " " + gitInfo)
	percentUsed = ph(iconGauge + " " + percentUsed)

	left := lipgloss.JoinHorizontal(lipgloss.Top, envName, " · ", src, "  ", gitInfo, "  ", title, "  ", statusMarker+" "+shortStatus, " ", counter)
	right := lipgloss.JoinHorizontal(lipgloss.Top, percentUsed, " · ", currContext, "/", maxContext)
	pad := m.root.subwidth - lipgloss.Width(left) - lipgloss.Width(right)
	if pad < 1 {
		pad = 1
	}
	line1 := lipgloss.JoinHorizontal(lipgloss.Top, left, strings.Repeat(" ", pad), right)

	left2 := lipgloss.JoinHorizontal(lipgloss.Top, agent, " · ", model)
	pad2 := m.root.subwidth - lipgloss.Width(left2) - lipgloss.Width(usageInfo)
	if pad2 < 1 {
		pad2 = 1
	}
	line2 := lipgloss.JoinHorizontal(lipgloss.Top, left2, strings.Repeat(" ", pad2), usageInfo)
	m.chatStatus = lipgloss.JoinVertical(lipgloss.Left, line1, line2)
}

func fmtTokens(n int32) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func fmtDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	mins := int(d.Minutes())
	return fmt.Sprintf("%dm%.0fs", mins, d.Seconds()-float64(mins*60))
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
	height -= 2 // input border (top and bottom)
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

func (m *chatModel) updateProcessing() {
	atBottom := m.viewport.AtBottom()
	m.updateMessagesFromEvents()
	m.updateChatStatus()
	if atBottom {
		m.viewport.GotoBottom()
	}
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

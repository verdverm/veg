package views

import (
	"fmt"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/dialogs"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/utils"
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
	"github.com/verdverm/veg/pkg/agent/agents"
	"github.com/verdverm/veg/pkg/agent/config"
	rootconfig "github.com/verdverm/veg/pkg/config"
)

type chatModel struct {
	root   *Model
	keymap chatKeymap

	// model specific
	viewport   viewport.Model
	textarea   textarea.Model
	agentStyle lipgloss.Style

	// current session activity (env setup, context loading, ...), separate
	// from chat message streaming. Shown as a status line above the input.
	activity     string
	toolProgress map[string]map[int]string

	// in-app drag selection over the history viewport
	sel utils.Selection

	// manual double-click detection: bubbletea v2 emits no double-click event,
	// so two clicks within doubleClickWindow at nearly the same position count.
	lastClick              time.Time
	lastClickX, lastClickY int
}

const (
	CHAT_INPUT_MIN_HEIGHT = 1
	CHAT_INPUT_MAX_HEIGHT = 10

	// doubleClickWindow bounds a second click of the same user message and
	// doubleClickSlack is how far it may sit from the first click's position.
	doubleClickWindow = 400 * time.Millisecond
	doubleClickSlack  = 2
)

// nerd font glyphs for the chat info area
const (
	iconFolder = ""
	iconGit    = ""
	iconTitle  = "§"
	iconCheck  = ""
	iconGauge  = ""
	iconCode   = ""
	iconAgent  = "@"
	iconModel  = "󱚤"
	iconEnv    = "󰐋"
	iconUp     = ""
	iconDown   = ""
	iconDB     = ""
	iconClock  = ""
	iconHost   = "󰋜"
	iconCross  = "✗"
	iconBang   = "!"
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

	// select-all and copy with ctrl+a / ctrl+c inside the textarea
	ta.KeyMap.LineStart.SetKeys("home")
	ta.KeyMap.SelectAll.SetKeys("ctrl+a")
	ta.KeyMap.CopySelection.SetKeys("ctrl+c")

	return &chatModel{
		root:       root,
		keymap:     chatKeymapDefaults,
		textarea:   ta,
		viewport:   vp,
		agentStyle: lipgloss.NewStyle().Foreground(lipgloss.Color("2")),
	}
}

func (m *chatModel) Layers() []*lipgloss.Layer {
	if m.textarea.Focused() {
		m.textarea.Prompt = m.agentStyle.Render("┃ ")
	} else {
		m.textarea.Prompt = "┃ "
	}

	chatStatus := m.renderChatStatus()
	m.resizeViewport(chatStatus)

	layers := []*lipgloss.Layer{
		lipgloss.NewLayer(m.viewport.View()).ID(chatLayerMessages),
	}
	if status := m.statusText(); status != "" {
		layers = append(layers, lipgloss.NewLayer(status).ID(chatLayerStatus))
	}
	if m.root.err != nil {
		err := lipgloss.NewStyle().Width(max(1, m.root.subwidth)).Render(activityErrStyle.Render(m.root.err.Error()))
		layers = append(layers, lipgloss.NewLayer(err).ID(chatLayerError))
	}
	layers = append(layers, lipgloss.NewLayer(inputStyle.Render(m.textarea.View())).ID(chatLayerInput))
	if chatStatus != "" {
		layers = append(layers, lipgloss.NewLayer(chatStatus).ID(chatLayerInfo))
	}
	return utils.StackLayers(layers...)
}

func (m *chatModel) HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd {
	switch id {
	case chatLayerMessages:
		switch msg := msg.(type) {
		case tea.MouseWheelMsg:
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return cmd
		case tea.MouseClickMsg:
			if utils.IsLeftClick(msg) {
				now := time.Now()
				double := now.Sub(m.lastClick) < doubleClickWindow &&
					abs(m.lastClickX-relX) <= doubleClickSlack && abs(m.lastClickY-relY) <= doubleClickSlack
				m.lastClick, m.lastClickX, m.lastClickY = now, relX, relY

				// copy-on-click: on a double click over a user prompt, copy the
				// original message text instead of starting a selection.
				if double {
					if text := m.userPromptTextAt(relY); text != "" {
						return copyUserPromptCmd(text)
					}
				}

				m.textarea.Blur()
				m.sel.Click(&m.viewport, relX, relY, msg.Mod&tea.ModShift != 0)
			}
		case tea.MouseMotionMsg:
			if msg.Button == tea.MouseLeft {
				m.sel.Drag(&m.viewport, relX, relY)
			}
		case tea.MouseReleaseMsg:
			if msg.Button == tea.MouseLeft {
				m.sel.Release(&m.viewport)
			}
		}

	case chatLayerError:
		if msg, ok := msg.(tea.MouseClickMsg); ok && utils.IsLeftClick(msg) {
			text := m.root.err.Error()
			return func() tea.Msg {
				if err := utils.WriteClipboard(text); err != nil {
					return ErrMsg(err)
				}
				return utils.CopiedMsg{}
			}
		}

	case chatLayerStatus, chatLayerInfo:
		// Wheel over chrome scrolls history too; scroll works regardless of
		// focus or which region is under the pointer.
		if wheel, ok := msg.(tea.MouseWheelMsg); ok {
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(wheel)
			return cmd
		}

	case chatLayerInput:
		switch msg := msg.(type) {
		case tea.MouseWheelMsg:
			var cmd tea.Cmd
			m.textarea, cmd = m.textarea.Update(msg)
			return cmd
		case tea.MouseClickMsg:
			if utils.IsLeftClick(msg) {
				m.sel.Clear(&m.viewport)
				return m.textarea.Focus()
			}
		}
	}
	return nil
}

func (m *chatModel) Init() tea.Cmd {
	return textarea.Blink
}

// userPromptTextAt returns the original (unstyled) text of the user message
// whose rendered box covers content row relY, or "" when the row belongs to
// any other component.
func (m *chatModel) userPromptTextAt(relY int) string {
	row := m.viewport.YOffset() + relY
	start := 0
	for _, c := range m.root.components {
		if c.kind == componentUser && row >= start && row < start+len(c.lines) {
			return c.original
		}
		start += len(c.lines)
		// renderMessages inserts blank separators between components: one line
		// after an agent component, two lines after a user component.
		if c.kind == componentUser {
			start += 2
		} else {
			start += 1
		}
	}
	return ""
}

// copyUserPromptCmd writes a user message's original text to the clipboard.
func copyUserPromptCmd(text string) tea.Cmd {
	return func() tea.Msg {
		if err := utils.WriteClipboard(text); err != nil {
			return ErrMsg(err)
		}
		return utils.CopiedMsg{}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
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
	// Mouse events route by pointer position (utils.LayerHitMsg -> HandleMouse),
	// never by focus: feeding them to the focused component makes wheel
	// scroll the textarea instead of the history and breaks click-to-focus.
	_, isMouse := msg.(tea.MouseMsg)
	if !historyKey && !isMouse {
		if m.textarea.Focused() {
			m.textarea, tiCmd = m.textarea.Update(msg)
		} else {
			m.viewport, vpCmd = m.viewport.Update(msg)
		}
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.viewport.SetWidth(m.root.subwidth)
		// The input style draws a top/bottom border: keep two columns for
		// it so typed text wraps inside the visible area.
		m.textarea.SetWidth(m.root.subwidth - 2)
		m.renderMessagesTo()

	case TickMsg:
		if m.root.sessionProcessing() {
			m.updateProcessing()
		}

	case activityMsg:
		if msg.Stage == agents.StageExec {
			if m.toolProgress == nil {
				m.toolProgress = make(map[string]map[int]string)
			}
			if m.toolProgress[msg.CallID] == nil {
				m.toolProgress[msg.CallID] = make(map[int]string)
			}
			m.toolProgress[msg.CallID][msg.Index] = msg.Status
			// Route through renderMessagesTo so progress updates keep the same
			// follow-bottom pinning (and selection handling) as streaming.
			m.renderMessagesTo()
			return m, nil
		}
		// session activity update (env setup, context loading, ...), shown
		// as a status line. Separate from sessionUpdatesMsg streaming: this
		// never touches the message viewport.
		if msg.Err != nil {
			m.activity = activityErrStyle.Render("✗ " + msg.Message)
		} else if msg.Done {
			m.activity = ""
		} else if msg.Status == agents.StatusCreate {
			m.activity = activityStyle.Render(m.root.processingMarker() + " " + msg.Message)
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
		case key.Matches(msg, m.keymap.block) && (m.sel.Selecting || m.sel.Has()):
			m.sel.ToggleBlock(&m.viewport)
			return m, nil

		case key.Matches(msg, m.keymap.copy):
			if m.sel.Has() {
				return m, m.sel.CopyCmd(&m.viewport)
			}
			if m.textarea.Focused() {
				if cmd := m.textarea.CopySelection(); cmd != nil {
					return m, cmd
				}
			}

		case key.Matches(msg, m.keymap.back) && m.sel.Has():
			m.sel.Clear(&m.viewport)
			return m, nil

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
			m.renderMessagesTo()
			return m, nil

		case key.Matches(msg, m.keymap.thoughtVerbosity):
			m.root.thoughtVerbosity = m.root.thoughtVerbosity.next()
			m.renderMessagesTo()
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
				content := strings.TrimLeft(m.textarea.Value(), " \t\r\n")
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
							// Costs are per model: reprice the session now rather
							// than leaving amounts computed under the old rates.
							m.root.recomputeCosts()
						case "env":
							if len(parts) == 1 {
								m.root.currEnvName = ""
							} else {
								m.root.currEnvName = parts[1]
							}
							m.root.setState("envName", m.root.currEnvName)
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
								m.root.currEnvName = ""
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
							m.root.currEnvName = p.Env
							m.root.setState("agent", m.root.currAgent)
							m.root.setState("model", m.root.currModel)
							m.root.setState("envName", m.root.currEnvName)
							m.root.recomputeCosts()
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

						case "title":
							arg := strings.Join(parts[1:], " ")
							m.root.msg = "setting title with: " + arg
							if len(parts) == 1 {
								// clear, eventually automate
								m.root.currTitle = ""
							} else if len(parts) == 2 {
								m.root.currTitle = arg
							} else {
								m.root.err = fmt.Errorf("invalid args for $title %q", arg)
								return m, nil
							}

							m.root.setState("title", m.root.currTitle)
							return m, nil

						default:
							// user error
							m.root.err = fmt.Errorf("unknown command %q on line %d", fpart, l)
							return m, nil

						}
					}
					m.root.msg = "success!"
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
	case ErrMsg:
		m.root.err = msg
		return m, nil
	}

	return m, tea.Batch(tiCmd, vpCmd)
}

func (m *chatModel) View() tea.View {
	return tea.NewView(lipgloss.NewCompositor(m.Layers()...).Render())
}

func (m *chatModel) DialogSpecs() []*dialogs.Spec {
	return []*dialogs.Spec{dialogs.Settings, dialogs.Models, dialogs.Agents, dialogs.Envs, dialogs.History, dialogs.Help}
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
  drag             select history text
  shift+drag       extend selection
  v with selection toggle block selection
  ctrl+a           select all in input
  ctrl+c           copy selection (input or history)
  backspace/delete delete input selection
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
  ctrl+a  agents (when input is not focused; ctrl+a in the input selects all)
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
	m.viewport.GotoBottom()
	return tea.Batch(
		m.root.requestSessionLoad(m.root.currSid),
		m.root.refreshQueueStateCmd(m.root.currSid),
	)
}

// renderChatStatus formats the root's current data for the current width.
// Session loading and stream processing own all data updates.
func (m *chatModel) renderChatStatus() string {
	// Costs are stored amounts recomputed on stats refreshes and a one-shot
	// fetch landing. When the fetch lands after that, or the resolved model
	// differs from what the last recompute used, reprice now so priced models
	// show real amounts instead of $-.---; models without upstream pricing
	// keep the placeholder.
	if m.root.modelInfoForRender() != nil {
		m.root.computeSessionCosts(m.root.chatEvents())
	}

	title := "no session"
	if m.root.session != nil {
		title = m.root.currSessTitle
		if title == "" {
			title = "no title"
		}
	}

	src := m.root.currDir
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		prefix := "file://" + home
		if strings.HasPrefix(src, prefix) {
			src = "~" + strings.TrimPrefix(src, prefix)
		}
	}

	phStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	ph := phStyle.Render
	gitInfo := m.root.sessionGitLine()
	// Both come from the compute pass: the window is a model property, and
	// the percent is derived from it plus the latest usage.
	percentUsed := "?"
	maxContext := "?"
	gaugeKnown := false
	gauge := infoTokensStyle
	if m.root.contextWindow > 0 {
		maxContext = fmtTokens64(m.root.contextWindow)
		if usage := m.root.sessionLatestUsage; usage != nil && usage.TotalTokenCount > 0 {
			pct := float64(usage.TotalTokenCount) / float64(m.root.contextWindow) * 100
			percentUsed = fmt.Sprintf("%.1f%%", pct)
			gaugeKnown = true
			gauge = gaugeStyle(pct)
		}
	}

	shortStatus := "new"
	statusStyle := infoStatusNewStyle
	statusMarker := ""
	if m.root.sessionLastEvent != nil {
		shortStatus = "done"
		statusStyle = infoStatusDoneStyle
		statusMarker = iconCheck
	}
	if m.root.sessionProcessing() {
		shortStatus = "running"
		if last := m.root.sessionLastEvent; last != nil && last.Content != nil {
			shortStatus = "replying"
			for _, part := range last.Content.Parts {
				if part == nil {
					continue
				}
				if part.FunctionCall != nil {
					shortStatus = "tooling"
				} else if part.Thought {
					shortStatus = "thinking"
				}
			}
		}
		statusStyle = infoStatusRunStyle
		statusMarker = m.root.processingMarker()
	}

	work := m.root.sessionWorkDuration
	if last := m.root.sessionLastEvent; last != nil && m.root.sessionProcessing() && !last.Partial {
		work += time.Since(last.Timestamp)
	}
	counter := infoDurationStyle.Render(fmtDuration(work))
	turnEvents := formatTurnEventCounts(m.root.sessionTurns, m.root.sessionEvents, false)

	currContext := infoTokensStyle.Render("0")
	maxContext = infoTokensStyle.Render(maxContext)
	if usage := m.root.sessionLatestUsage; usage != nil {
		currContext = infoTokensStyle.Render(fmtTokens(usage.TotalTokenCount))
	}
	usageInfo := formatSessionUsage(m.root)

	title = infoTitleStyle.Render(iconTitle + " " + title)
	src = infoSrcStyle.Render(iconFolder + " " + src)
	if gitInfo != "" {
		gitInfo = infoGitTagStyle.Render(m.root.gitIconSlot(m.root.gitStatsPending)) + " " + gitInfo
	} else if m.root.gitStatsPending {
		gitInfo = infoGitTagStyle.Render(m.root.gitIconSlot(true))
	}
	if gaugeKnown {
		percentUsed = gauge.Render(iconGauge + " " + percentUsed)
	} else {
		percentUsed = ph(iconGauge + " " + percentUsed)
	}

	agent := infoAgentStyle.Render(iconAgent + " " + m.root.currAgent)
	model := infoModelStyle.Render(iconModel + " " + m.root.currModel)
	envName := infoEnvStyle.Render(iconEnv + " " + m.root.currEnvName)
	currEnv := infoEnvStyle.Render(trimEnvRegistry(m.root.currEnv))

	// line 1: src, git, title, then a gap and the right-aligned status.
	left := lipgloss.JoinHorizontal(lipgloss.Top, title, " · ", src, " · ", gitInfo)
	status := statusStyle.Render(shortStatus)
	if statusMarker != "" {
		status = statusStyle.Render(statusMarker + " " + shortStatus)
	}
	right := lipgloss.JoinHorizontal(lipgloss.Top,
		status, " ", counter, " ", turnEvents, " · ", percentUsed, " ", currContext, "/", maxContext)
	pad := max(1, m.root.subwidth-lipgloss.Width(left)-lipgloss.Width(right))
	line1 := lipgloss.JoinHorizontal(lipgloss.Top, left, strings.Repeat(" ", pad), right)

	left2 := lipgloss.JoinHorizontal(lipgloss.Top, agent, " · ", model, " · ", envName, " ", currEnv)
	pad2 := max(1, m.root.subwidth-lipgloss.Width(left2)-lipgloss.Width(usageInfo))
	line2 := lipgloss.JoinHorizontal(lipgloss.Top, left2, strings.Repeat(" ", pad2), usageInfo)
	return lipgloss.JoinVertical(lipgloss.Left, line1, line2)
}

func formatSessionUsage(m *Model) string {
	usage := m.sessionTotalUsage
	cacheRead := usage.CachedContentTokenCount
	unCached := usage.PromptTokenCount - cacheRead
	rate := 0.0
	if usage.PromptTokenCount > 0 {
		rate = float64(cacheRead) / float64(usage.PromptTokenCount) * 100
	}
	cost, hasCost := m.sessionCost()
	if !hasCost {
		// no pricing reported for the model, keep the placeholder
		cost = "-.---"
	}
	return lipgloss.JoinHorizontal(lipgloss.Top,
		iconUp+" ",
		infoTokensStyle.Render(fmtTokens(usage.PromptTokenCount)),
		" (",
		infoTokensStyle.Render(fmtTokens(unCached)),
		" + ",
		iconDB+" ",
		infoTokensStyle.Render(fmtTokens(cacheRead)),
		") ",
		iconDown+" ",
		infoTokensStyle.Render(fmtTokens(usage.CandidatesTokenCount)),
		" ",
		infoCacheRateStyle.Render(fmt.Sprintf("%.1f%%", rate)),
		" | ",
		infoCostStyle.Render("$"+cost),
	)
}

// formatTurnEventCounts renders the session-wide [turns:events] counters.
func formatTurnEventCounts(turns, events int, padded bool) string {
	if padded {
		return infoTurnStatsStyle.Render(fmt.Sprintf("%3d-%d", turns, events))
	}
	return infoTurnStatsStyle.Render(fmt.Sprintf("%d-%d", turns, events))
}

func fmtTokens(n int32) string {
	return fmtTokens64(int64(n))
}

func fmtTokens64(n int64) string {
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

func (m *chatModel) resizeViewport(chatStatus string) {
	height := m.root.subheight - m.textarea.Height()
	height -= 2 // input border (top and bottom)
	if status := m.statusText(); status != "" {
		height -= lipgloss.Height(status)
	}
	if m.root.err != nil {
		height -= lipgloss.Height(lipgloss.NewStyle().Width(max(1, m.root.subwidth)).Render(activityErrStyle.Render(m.root.err.Error())))
	}
	if chatStatus != "" {
		height -= lipgloss.Height(chatStatus)
	}
	m.viewport.SetHeight(max(0, height))
}

// nearBottom reports whether the viewport is (effectively) scrolled to the
// end of its content. The slack band (tui.scroll.nearBottomSlack in the config)
// absorbs off-by-one offsets and height churn so streaming updates keep
// following the newest text instead of freezing mid-stream.
func (m *chatModel) nearBottom() bool {
	if m.viewport.AtBottom() {
		return true
	}
	slack := max(0, rootconfig.Veg.Tui.Scroll.NearBottomSlack)
	if slack == 0 {
		return false
	}
	// The history content is pre-wrapped to the viewport width, so total
	// lines are the max y-offset plus the viewport height.
	maxOffset := m.viewport.TotalLineCount() - m.viewport.Height()
	return maxOffset > 0 && m.viewport.YOffset() >= maxOffset-slack
}

// renderMessagesTo re-renders the message viewport, keeping it pinned to the
// bottom when it was (effectively) already at the bottom beforehand. Every
// path that swaps viewport content must use this so tool output filling in
// during a stream can never freeze the view mid-append.
func (m *chatModel) renderMessagesTo() {
	follow := m.nearBottom()
	m.updateMessagesFromEvents()
	if follow {
		m.viewport.GotoBottom()
	}
}

func (m *chatModel) updateProcessing() {
	follow := m.nearBottom()
	if !m.sel.Selecting && !m.sel.Has() {
		m.updateMessagesFromEvents()
	}
	if follow {
		m.viewport.GotoBottom()
	}
}

func (m *chatModel) updateMessagesFromEvents() {
	// Content changes invalidate any in-progress selection (byte offsets into
	// the old content); the viewport also clears its highlights on SetContent.
	m.sel = utils.Selection{}
	if m.root.session == nil {
		m.viewport.SetContent("")
		return
	}

	messages := renderMessages(m.root)
	content := strings.Join(messages, "\n") + "\n\n\n\n"
	// The content is already wrapped to the viewport width during rendering
	// (glamour wraps at subwidth, which equals the viewport width). Re-wrapping
	// here with a Width style runs lipgloss's wrap writer over the multiline
	// block a second time and re-emits the active pen style at every line
	// boundary, duplicating styled inline glyphs (e.g. the pending-call spinner)
	// onto every wrapped line of an entry. Pass the content through unchanged.
	m.viewport.SetContent(content)

	// Components pre-wrap to their own width, so the viewport never soft wraps:
	// content rows stay one-to-one with visible rows, which is what the scroll
	// offsets and selection coordinates assume.
	// m.viewport.SoftWrap = false
	// lines := renderMessages(m.root)
	// m.viewport.SetContentLines(append(lines, "", "", "", ""))
}

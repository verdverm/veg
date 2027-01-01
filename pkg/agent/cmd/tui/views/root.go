package views

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/agents"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/alerts"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/dialogs"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/messages"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/utils"
	"github.com/verdverm/veg/pkg/agent/models"
	aruntime "github.com/verdverm/veg/pkg/agent/runtime"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/common"
	"github.com/verdverm/veg/pkg/agent/services/environ"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
	"github.com/verdverm/veg/pkg/consts"
	"github.com/verdverm/veg/pkg/runtime"
)

// ErrMsg is aliased from utils so pages and the runtime share one type.
type ErrMsg = utils.ErrMsg

const rootLayerHeader = "header"

// activityMsg carries a session activity update (env creation, context
// loading, ...) to the TUI. This is separate from chat streaming, which
// arrives via sessionUpdatesMsg from the runtime session subscription.
type activityMsg struct {
	agents.Activity
}

type ViewModel interface {
	init(root *Model)
}

type Model struct {
	// the core runtimes we can work with
	R  *runtime.Runtime
	AR *aruntime.Runtime

	spinner spinner.Model

	// sizing
	width, height       int
	subwidth, subheight int

	// keymap, help, and terminal colors
	keymap  rootKeymap
	isDark  bool
	dialogs dialogs.Manager

	// curr view
	curr      tea.Model
	currIdx   int
	currName  string
	currTitle string
	currStyle lipgloss.Style

	// views
	// main mainModel
	// TODO, map this?
	list *listModel
	info *infoModel
	chat *chatModel

	// other fields
	msg string
	err error

	// session bookkeeping
	toolVerbosity    toolVerbosity
	thoughtVerbosity thoughtVerbosity
	streamingEvents  map[string]*session.Event
	streamingOrder   []string

	// Retained Session > Message > Part component tree.
	chatHistory *messages.Session

	currSid             string
	currSessTitle       string
	session             session.Session
	asession            *common.Session
	sessionLatestUsage  *genai.GenerateContentResponseUsageMetadata
	sessionTotalUsage   genai.GenerateContentResponseUsageMetadata
	sessionWorkDuration time.Duration
	sessionLastEvent    *session.Event

	// Session-wide turn/event counts, computed with the session stats.
	sessionTurns  int
	sessionEvents int

	// Cost accounting for the current session. These are computed with the
	// session stats (on session load and on each event batch), never during
	// rendering: the chat history, the turn summaries, and the session info
	// area all format values that already exist here.
	costRates  costRates          // rates behind the stored values; zero means unpriced
	totalCost  float64            // USD across every usage-bearing event
	eventCosts map[string]float64 // per message, keyed by event ID
	turnCosts  map[string]float64 // per turn, keyed by the anchor agent event ID

	// Context window reported for the current model, computed with the
	// costs. Zero means the upstream did not report one.
	contextWindow int64

	// Set once the runtime's startup /v1/models fetch is visible, so the
	// costs can be recomputed exactly once when it lands.
	modelFetchSeen bool

	// alerts renders transient notifications (e.g. "Copied!") as an overlay
	// in the bottom right corner of the screen.
	alerts *alerts.Alerts

	// preset / options bookkeeping
	currPreset        string
	currAgent         string
	currModel         string
	currEnvName       string
	currEnv           string
	currOrigEnv       string
	currDir           string
	parallelToolCalls bool

	// git branch + dagger diff summaries, keyed by environ version pair.
	// Fetches run in background cmds; results are immutable per pair.
	envStatsCache   map[string]*envStats
	envStatsPending map[string]bool
	envStatsQueried map[string]bool

	// Last displayed text per pair. Text is sticky: a pair keeps showing its
	// previous text (plus a spinner while fetching) instead of flashing a
	// loading placeholder, so the status area only changes on real updates.
	gitInfoTextCache string
	turnTextCache    map[string]string

	// Session-wide git working-tree stats (environ.GitStats). Mutable, so
	// recomputed on env version change and after gitStatsRefreshInterval.
	gitStatsEnv     string
	gitStatsAt      time.Time
	gitStatsPending bool

	// program is set by the cmd layer before p.Run(), enabling Send from the
	// session subscription's batching goroutine.
	program *tea.Program

	// Asynchronous database request state. Revisions prevent stale results
	// from replacing a newer session snapshot or queue state.
	sessionRevision      uint64
	sessionLoadPending   bool
	sessionLoadAgain     bool
	sessionCreatePending bool
	queueRevision        uint64

	// Read-only cache of server-owned queue state for the selected session.
	queueCount     int
	activePromptID string
	promptSub      *aruntime.PromptSubscription
	promptSubSid   string

	// sid to load on startup, set from the CLI (--sid)
	initialSid string
}

// SetProgram wires the running tea.Program into the model. Must be called
// before p.Run() so the subscription goroutine can push update batches.
func (m *Model) SetProgram(p *tea.Program) {
	m.program = p
}

var pageNames = []string{"list", "chat", "info"}

type ChatOptions struct {
	Agent             string
	Model             string
	Env               string
	Src               string
	ParallelToolCalls bool
}

func InitialModel(R *runtime.Runtime, AR *aruntime.Runtime, view string, opts *ChatOptions) (*Model, error) {
	// the core runtime has loaded the CUE config, so tui.theme is decoded
	applyConfigTheme()

	w := 50
	h := 25

	if view == "" {
		view = "list"
	}
	cs := lipgloss.NewStyle().Foreground(lipgloss.Color("5"))

	m := &Model{
		R:      R,
		AR:     AR,
		width:  w,
		height: h,
		keymap: rootKeymapDefaults,
		isDark: true,
		err:    nil,

		toolVerbosity:    toolVerbosityCompact,
		thoughtVerbosity: thoughtVerbosityLine,

		envStatsCache:   make(map[string]*envStats),
		envStatsPending: make(map[string]bool),
		envStatsQueried: make(map[string]bool),
		turnTextCache:   make(map[string]string),

		// curr:      sess,
		currName:  view,
		currStyle: cs,
		currIdx:   0,
		spinner:   spinner.New(spinner.WithSpinner(spinner.Dot)),
		// sess:      sess,
	}

	// NerdFont symbols, shown bottom right for four seconds.
	m.alerts = alerts.NewAlerts(50)

	switch view {
	case "list":
		vm := initialSessionsModel(m)
		m.list = vm
		m.curr = vm
	case "chat":
		vm := initialChatModel(m)
		m.chat = vm
		m.curr = vm
	default:
		return nil, fmt.Errorf("unknown view %q", view)
	}

	// Seed the initial session with configured defaults, then apply CLI overrides.
	if AR != nil {
		if cfg := AR.GetAgenticConfig(); cfg != nil {
			m.currAgent = cfg.Defaults.Agent
			m.currModel = cfg.Defaults.Model
			m.currEnvName = cfg.Defaults.Environ
		}
	}
	if opts != nil {
		if opts.Agent != "" {
			m.currAgent = opts.Agent
		}
		if opts.Model != "" {
			m.currModel = opts.Model
		}
		if opts.Env != "" {
			m.currEnvName = opts.Env
		}
		m.currDir = opts.Src
		m.parallelToolCalls = opts.ParallelToolCalls
	}

	return m, nil
}

type TickMsg time.Time

// Send a message every second.
func (m *Model) runTick() tea.Cmd {
	return tea.Every(time.Millisecond*300, func(t time.Time) tea.Msg {
		return TickMsg(t)
	})
}

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.runTick(), tea.RequestBackgroundColor, m.spinner.Tick}
	if m.list != nil {
		cmds = append(cmds, m.requestSessionList())
	}
	if m.initialSid != "" {
		m.currSid = m.initialSid
		m.initialSid = ""
		m.resumeSessionQueue(m.currSid)
		loadCmd := m.requestSessionLoad(m.currSid)
		cmds = append(cmds, loadCmd)
		return tea.Batch(cmds...)
	}
	return tea.Batch(cmds...)
}

// lookupModelInfo resolves the rich metadata for a configured model name,
// via its configured upstream ID and base URL. The session's model is used
// when set, otherwise the configured default. Pure memory lookup into the
// runtime's startup fetch; returns nil when the model is not in the cache.
func (m *Model) lookupModelInfo(name string) *models.ModelInfo {
	if m.AR == nil {
		return nil
	}
	agentic := m.AR.GetAgenticConfig()
	if agentic == nil {
		return nil
	}
	if name == "" {
		name = agentic.Defaults.Model
	}
	if name == "" {
		return nil
	}
	id, base := name, ""
	if mc, ok := agentic.Models[name]; ok {
		if mc.Id != "" {
			id = mc.Id
		}
		base = strings.TrimRight(strings.TrimSpace(mc.BaseURL), "/")
	}
	if info := m.AR.GetModelInfos()[base][id]; info != nil {
		return info
	}

	// Nothing resolved from session/config storage: fall back to the
	// startup fetch itself, matched on the upstream model IDs.
	return m.fetchedModelInfo(name)
}

// fetchedModelInfo resolves metadata straight from the startup-fetched
// upstream model lists, ignoring config. Session state, presets, and agent
// defaults can all name a model that config does not (or no longer) has:
// an upstream ID, a provider-prefixed ID, or a key that drifted. Matching
// the fetched IDs keeps the costs and context gauge consistent with the
// models dialog instead of falling back to placeholders.
func (m *Model) fetchedModelInfo(name string) *models.ModelInfo {
	if name == "" {
		return nil
	}
	// "glm-5.3" also matches a fetched "vendor/glm-5.3"
	suffix := "/" + name

	var loose *models.ModelInfo
	for _, infos := range m.AR.GetModelInfos() {
		if info := infos[name]; info != nil {
			return info
		}
		if loose != nil {
			continue
		}
		// deterministic across map order
		for _, id := range slices.Sorted(maps.Keys(infos)) {
			if info := infos[id]; info != nil && strings.HasSuffix(id, suffix) {
				loose = info
				break
			}
		}
	}
	return loose
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var (
		mainCmd tea.Cmd
		tickCmd tea.Cmd
	)

	if msg == nil {
		return m, tea.Sequence(mainCmd)
	}

	// this is getting message, especially the key handling, which has been resistant to nested handling and passing around control
	switch msg := msg.(type) {
	case utils.LayerHitMsg:
		// Mouse events are routed by pointer position via the compositor hit
		// test, never by keyboard focus. RelX/RelY are layer-relative.
		var cmd tea.Cmd
		switch {
		case msg.ID == dialogs.LayerID:
			cmd = m.dialogs.Update(msg.Mouse)
		case msg.ID == rootLayerHeader:
			// ignore
		default:
			if h, ok := m.curr.(utils.MouseHandler); ok {
				cmd = h.HandleMouse(msg.ID, msg.Mouse, msg.RelX, msg.RelY)
			}
		}
		return m, tea.Sequence(cmd, tickCmd)

	case utils.CopiedMsg:
		// The alert is the dedicated copy feedback; no status line message.
		m.alerts.Show(alerts.LevelInfo, "Copied!", 4*time.Second, alerts.BottomRightPosition)
		return m, nil

	case dialogs.SelectMsg:
		var cmd tea.Cmd
		switch msg.Name {
		case "model":
			cmd = m.applySelectedModel(msg.Value)
		case "agent":
			cmd = m.applySelectedName("agent", msg.Value)
		case "environ":
			cmd = m.applySelectedName("environ", msg.Value)
		}
		m.dialogs.Close()
		return m, cmd

	case sessionUpdatesMsg:
		if msg.sid != m.currSid {
			return m, nil
		}
		for _, event := range msg.events {
			m.recordStreamEvent(msg.sid, event)
		}
		if len(msg.events) > 0 {
			m.refreshSessionStats()
		}
		if m.chat != nil {
			if msg.activity != nil {
				_, _ = m.chat.Update(activityMsg{Activity: *msg.activity})
			}
			if len(msg.events) > 0 && m.currName == "chat" {
				m.chat.renderMessagesTo()
			}
		}
		if len(msg.errs) > 0 {
			m.err = errors.Join(msg.errs...)
		}
		var cmds []tea.Cmd
		if msg.terminal {
			cmds = append(cmds, m.requestSessionLoad(msg.sid))
		}
		if msg.queueDirty {
			cmds = append(cmds, m.refreshQueueStateCmd(msg.sid))
		}
		return m, tea.Batch(cmds...)

	case sessionCreatedMsg:
		m.sessionCreatePending = false
		if msg.err != nil {
			m.err = msg.err
			m.msg = "session create failed: " + msg.err.Error()
			return m, nil
		}
		if err := m.setSession(msg.session); err != nil {
			m.err = err
			return m, nil
		}
		if m.chat != nil {
			m.chat.textarea.Focus()
			m.chat.renderMessagesTo()
		}
		m.msg = "session created"
		return m, nil

	case sessionDeletedMsg:
		if msg.err != nil {
			m.err = msg.err
		} else {
			m.msg = "session deleted"
		}
		return m, m.requestSessionList()

	case sessionListMsg:
		if m.list == nil {
			return m, nil
		}
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.list.setSessions(msg.summaries)
		return m, nil

	case stateSavedMsg:
		if msg.err != nil {
			m.err = fmt.Errorf("failed to set state %q: %w", msg.key, msg.err)
		}
		return m, nil

	case sessionLoadedMsg:
		if msg.sid != m.currSid || msg.revision != m.sessionRevision {
			return m, nil
		}
		m.sessionLoadPending = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		if err := m.setSession(msg.session); err != nil {
			m.err = err
			return m, nil
		}
		if m.chat != nil {
			m.chat.renderMessagesTo()
		}
		if m.sessionLoadAgain {
			m.sessionLoadAgain = false
			return m, m.requestSessionLoad(msg.sid)
		}
		return m, nil

	case envStatsMsg:
		delete(m.envStatsPending, msg.key)
		m.envStatsCache[msg.key] = msg.stats
		return m, nil

	case envStatsBatchMsg:
		for _, hit := range msg.hits {
			delete(m.envStatsPending, hit.key)
			m.envStatsCache[hit.key] = hit.stats
		}
		for _, key := range msg.misses {
			delete(m.envStatsPending, key)
		}
		return m, nil

	case gitStatsMsg:
		m.recordGitStats(msg)
		return m, nil

	case queueStateMsg:
		if msg.sid != m.currSid || msg.revision != m.queueRevision {
			return m, nil
		}
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.applyQueueState(msg.prompts)
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	// Keep a lightweight frame clock for elapsed-time updates.
	case TickMsg:
		tickCmd = m.runTick()
		// The startup /v1/models fetch is a background goroutine. Recompute
		// once when it first becomes visible so an already-loaded session
		// picks up real costs without waiting for its next event.
		m.maybeRecomputeAfterModelFetch()
		mainCmd = tea.Batch(mainCmd, m.refreshEnvStats(), m.refreshGitStats())

	case tea.WindowSizeMsg:
		m.height = msg.Height - 1
		m.width = msg.Width - 1
		m.currDims()
		_, cmd := m.curr.Update(msg)
		// include tickCmd so the redraw loop survives resizes
		return m, tea.Sequence(cmd, mainCmd, tickCmd)

	case tea.BackgroundColorMsg:
		m.isDark = msg.IsDark()
		applyTheme(m.isDark)
		if m.chat != nil {
			m.chat.applyTheme(m.isDark)
		}

	case tea.KeyPressMsg:
		if msg.String() == "ctrl+d" {
			return m, tea.Quit
		}
		if m.dialogs.Active() {
			if msg.String() == "esc" {
				m.dialogs.Close()
				return m, nil
			}
			return m, m.dialogs.Update(msg)
		}
		// dialogs don't fire while the chat input is focused, so keys like
		// ctrl+a reach the textarea (select all) instead of the agents dialog
		chatInputFocused := m.currName == "chat" && m.chat != nil && m.chat.textarea.Focused()
		if spec := dialogs.ForKey(dialogs.SpecsForView(m.curr), msg); spec != nil && !chatInputFocused {
			m.openDialog(spec)
			return m, nil
		}

		// handle normally
		// TODO, mode the input from list to this model, moves us towards a shared setup and possibility for bloomberg like UX
		switch {
		case key.Matches(msg, m.keymap.add):
			if (m.currName == "chat" && m.chat != nil && !m.chat.textarea.Focused()) || (m.currName == "list" && !m.list.input.Focused()) {
				viewCmd := m.updateCurrName("chat")
				m.chat.textarea.Focus()
				return m, tea.Batch(viewCmd, m.requestSessionCreate())
			}

		case key.Matches(msg, m.keymap.quit):
			// special handling of for chat
			var match bool
			// find situations we want to pass 'q' through and not quit
			if (m.currName == "chat" && m.chat != nil && m.chat.textarea.Focused()) || (m.currName == "list" && m.list.input.Focused()) {
				switch keypress := msg.String(); keypress {
				case "q":
					match = true
				}
			}
			if !match {
				return m, tea.Quit
			}
		}

		m.currDims()
		_, cmd := m.curr.Update(msg)
		return m, tea.Sequence(cmd, mainCmd, tickCmd)

	// Raw mouse messages are also delivered here by Bubble Tea, but routing
	// happens exclusively through View.OnMouse -> utils.LayerHitMsg. Swallow the
	// raw duplicates so components are not driven twice.
	case tea.MouseMsg:
		return m, nil

	// We handle errors just like any other message
	case ErrMsg:
		m.err = msg
		return m, nil
	}

	m.currDims()
	_, cmd := m.curr.Update(msg)
	dialogCmd := m.dialogs.Update(msg)
	return m, tea.Sequence(cmd, dialogCmd, mainCmd, tickCmd)
}

func (m *Model) View() tea.View {
	headerH := 0
	var headerLayer *lipgloss.Layer
	if m.currName != "chat" {
		var first string
		switch m.currName {
		case "list":
			first = "sessions"
		case "info":
			if m.currTitle != "" {
				first = m.currTitle
			} else if m.currSessTitle != "" {
				first = m.currSessTitle
			} else if m.currSid != "" {
				first = m.currSid
			}

		default:
			first = "error, unknown view: " + m.currName
		}

		first = m.currStyle.Render(first)

		err := lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Render("ok")
		if m.err != nil {
			err = lipgloss.NewStyle().Foreground(lipgloss.Color("8")).Render(m.err.Error())
		}

		header := lipgloss.JoinHorizontal(lipgloss.Top, err, " | ", first)
		headerLayer = lipgloss.NewLayer(header).ID(rootLayerHeader)
		headerH = lipgloss.Height(header)
	}

	var viewLayers []*lipgloss.Layer
	if provider, ok := m.curr.(utils.LayerProvider); ok {
		viewLayers = provider.Layers()
	} else {
		viewLayers = []*lipgloss.Layer{lipgloss.NewLayer(m.curr.View().Content)}
	}
	container := lipgloss.NewLayer("", viewLayers...).Y(headerH)

	rootLayers := []*lipgloss.Layer{container}
	if headerLayer != nil {
		rootLayers = append([]*lipgloss.Layer{headerLayer}, rootLayers...)
	}
	root := lipgloss.NewLayer("", rootLayers...)

	dialogLayer := m.dialogs.Layer(m.width, m.height)
	if dialogLayer != nil {
		// consume-all parity: only the dialog layer is hittable while open
		if headerLayer != nil {
			headerLayer.ID("")
		}
		for _, l := range viewLayers {
			l.ID("")
		}
		root.AddLayers(dialogLayer)
	}

	comp := lipgloss.NewCompositor(root)

	content := m.alerts.Render(comp.Render())
	view := tea.NewView(content)

	view.AltScreen = true
	// Mouse capture stays on permanently: selection is rendered in-app by the
	// component under the pointer (see selection.go), so scroll, click-to-focus,
	// and drag-select all coexist without toggling terminal mouse reporting.
	view.MouseMode = tea.MouseModeCellMotion

	view.OnMouse = func(msg tea.MouseMsg) tea.Cmd {
		return func() tea.Msg {
			mouse := msg.Mouse()
			hit := comp.Hit(mouse.X, mouse.Y)
			b := hit.Bounds()
			return utils.LayerHitMsg{
				ID:    hit.ID(),
				Mouse: msg,
				RelX:  mouse.X - b.Min.X,
				RelY:  mouse.Y - b.Min.Y,
			}
		}
	}

	// offset the chat input cursor to its layer's absolute position
	if m.currName == "chat" && m.chat != nil {
		if c := m.chat.textarea.Cursor(); c != nil {
			if l := comp.GetLayer(chatLayerInput); l != nil {
				c.X += l.GetX()
				c.Y += headerH + l.GetY() + 1 // +1 for the input's top border
				view.Cursor = c
			}
		}
	}

	return view
}

func (m *Model) updateCurr(i int) tea.Cmd {
	// update index
	lv := len(pageNames)
	i = (i + lv) % lv
	m.currIdx = i

	// update name
	cn := pageNames[i]
	m.currName = cn

	// update curr
	switch cn {
	case "info":
		if m.info == nil {
			m.info = initialInfoModel(m)
		}
		m.curr = m.info
		m.info.renderTab()
	case "list":
		if m.list == nil {
			m.list = initialSessionsModel(m)
		}
		m.curr = m.list
		m.list.updateRows()
		return m.requestSessionList()
	case "chat":
		if m.chat == nil {
			m.chat = initialChatModel(m)
		}
		m.curr = m.chat
		m.chat.textarea.Focus()
	}
	return nil
}

func (m *Model) updateCurrName(view string) tea.Cmd {
	// find name
	i := -1
	for j, v := range pageNames {
		if v == view {
			i = j
			break
		}
	}
	if i == -1 {
		m.msg = "unknown view: " + view
		return nil
	}

	return m.updateCurr(i)
}

func (m *Model) clearSession() {
	if m.promptSub != nil {
		m.promptSub.Close()
		m.promptSub = nil
		m.promptSubSid = ""
	}
	m.queueCount = 0
	m.activePromptID = ""
	m.sessionRevision++
	m.sessionLoadPending = false
	m.sessionLoadAgain = false
	m.queueRevision++
	m.err = nil
	m.msg = ""
	m.currSid = ""
	m.currTitle = ""
	m.session = nil
	m.asession = nil
	if m.chatHistory != nil {
		m.chatHistory.Reset()
	}
	m.clearStreamEvents()
	m.refreshSessionStats()

	// Session creation options belong to the selected session, not to the
	// next one. Leave them empty so SessionCreate resolves the current
	// configured defaults instead of inheriting values from a loaded chat.
	m.currPreset = ""
	m.currAgent = ""
	m.currModel = ""
	m.currEnvName = ""
	m.currEnv = ""
	m.currOrigEnv = ""
	m.gitInfoTextCache = ""
	m.gitStatsEnv = ""
	m.gitStatsAt = time.Time{}
	m.gitStatsPending = false
	m.currDir = ""
	if m.chat != nil {
		m.chat.viewport.SetContent("")
	}
	// Costs follow the (now cleared) model, not the previous session's.
	m.recomputeCosts()
}

type helpProvider interface {
	HelpText() string
}

func (m *Model) fullHelpText() string {
	var screen string
	if provider, ok := m.curr.(helpProvider); ok {
		screen = provider.HelpText()
	}

	return screen + `

General
  ctrl+?  help
  q       quit
  ctrl+d  quit`
}

func (m *Model) currDims() {
	m.subwidth = m.width
	m.subheight = m.height
}

// RequestSessionLoad loads an existing session by id once the program
// loop is running; the returned cmd is delivered by Init().
func (m *Model) RequestSessionLoad(sid string) {
	m.initialSid = sid
}

// CreateSession starts a session from the current options.
func (m *Model) CreateSession() error {
	if err := m.createSession(); err != nil {
		m.msg = "session create failed: " + err.Error()
		return err
	}
	return nil
}

func (m *Model) requestSessionCreate() tea.Cmd {
	if m.sessionCreatePending {
		return nil
	}
	agent := m.currAgent
	model := m.currModel
	envName := m.currEnvName
	dir := m.currDir
	title := m.currTitle
	srcUri := dir
	if srcUri == "" {
		d, err := filepath.Abs(".")
		if err != nil {
			m.err = err
			return func() tea.Msg { return sessionCreatedMsg{err: err} }
		}
		srcUri = "file://" + d
	}
	m.clearSession()
	m.currAgent, m.currModel, m.currEnvName, m.currDir, m.currTitle = agent, model, envName, dir, title
	m.sessionCreatePending = true
	m.msg = "creating session..."
	return func() tea.Msg {
		sess, err := common.SessionCreate(m.R.Ctx, m.AR, common.CreatePayload{
			User: consts.VEG_DEFAULT_USER, Title: title, Agent: agent, Model: model, EnvName: envName,
			Environ: &environ.EnvironCreateOptions{SrcUri: srcUri},
		})
		return sessionCreatedMsg{session: sess, err: err}
	}
}

func (m *Model) requestSessionDelete(sid string) tea.Cmd {
	if sid == "" {
		return nil
	}
	return func() tea.Msg {
		err := common.SessionDel(m.R.Ctx, m.AR, consts.VEG_DEFAULT_USER, sid)
		return sessionDeletedMsg{sid: sid, err: err}
	}
}

func (m *Model) createSession() error {
	// Preserve the next-session options across clearSession.
	agent := m.currAgent
	model := m.currModel
	envName := m.currEnvName
	dir := m.currDir
	title := m.currTitle

	m.clearSession()

	// default the environment to the current working directory when the
	// user has not set a dir or a named env. The exec/filesys agent tools
	// hard-require a Dagger environ in state "currEnv", so every session
	// must have one attached at creation time.
	// srcUri defaults to the current working directory when the user has
	// not set a dir ($dir). Independent of the envName: a named environ
	// provides the container, srcUri provides the source files attached
	// into it.
	// srcUri is independent of envName: the environ provides the container,
	// srcUri the source files.
	srcUri := dir
	if srcUri == "" {
		d, err := filepath.Abs(".")
		if err != nil {
			m.err = err
			return err
		}
		srcUri = "file://" + d
	}

	session, err := common.SessionCreate(m.R.Ctx, m.AR, common.CreatePayload{
		User:    consts.VEG_DEFAULT_USER,
		Title:   title,
		Agent:   agent,
		Model:   model,
		EnvName: envName,
		Environ: &environ.EnvironCreateOptions{
			SrcUri: srcUri,
		},
	})
	if err != nil {
		m.err = err
		return err
	}
	return m.setSession(session)
}

// requestSessionLoad coalesces terminal-event reconciliation to one database
// read at a time. A second request made while loading causes one follow-up.
func (m *Model) requestSessionLoad(sid string) tea.Cmd {
	if sid == "" {
		return nil
	}
	if m.sessionLoadPending {
		m.sessionLoadAgain = true
		return nil
	}
	m.sessionLoadPending = true
	m.sessionRevision++
	revision := m.sessionRevision
	return func() tea.Msg {
		sess, err := common.SessionGet(m.R.Ctx, m.AR, consts.VEG_DEFAULT_USER, sid)
		return sessionLoadedMsg{sid: sid, revision: revision, session: sess, err: err}
	}
}

// sendResultMsg is returned on the bubbletea event loop when an async
// sendMessage completes. SessionChat blocks while it runs the turn (and
// lazily creates the environ), so it must never be called on the UI thread.
type sendResultMsg struct {
	sess *common.Session
	err  error
}

func (m *Model) sendMessage(text string) tea.Cmd {
	p := &common.ChatPayload{
		User:              consts.VEG_DEFAULT_USER,
		Sid:               m.currSid,
		Agent:             m.currAgent,
		Model:             m.currModel,
		Text:              text,
		ParallelToolCalls: m.parallelToolCalls,
		OnActivity: func(activity agents.Activity) {
			if m.program != nil {
				m.program.Send(activityMsg{Activity: activity})
			}
		},
	}
	return func() tea.Msg {
		s, err := common.SessionChat(m.R.Ctx, m.AR, p)
		return sendResultMsg{sess: s, err: err}
	}
}

func (m *Model) delSession(sid string) error {
	err := common.SessionDel(m.R.Ctx, m.AR, consts.VEG_DEFAULT_USER, sid)
	if err != nil {
		m.err = err
		return err
	}
	m.clearSession()
	return nil
}

// setState persists a session-level setting (e.g. agent, model, envName)
// into the session state as a state-delta event, so that reloading the
// session (or the automatic reload after each message) restores the same
// values. No-op when there is no active session.
func (m *Model) setState(key string, val any) tea.Cmd {
	if m.session == nil {
		return nil
	}
	sid := m.currSid
	return func() tea.Msg {
		err := common.SessionStatePut(m.R.Ctx, m.AR, consts.VEG_DEFAULT_USER, sid, key, val)
		return stateSavedMsg{key: key, err: err}
	}
}

func (m *Model) resumeSessionQueue(sid string) {
	if m.AR != nil && m.AR.GetPromptQueue() != nil && sid != "" {
		m.AR.ResumeSessionQueue(sid)
	}
}

func (m *Model) setSession(session session.Session) error {
	// Reloading the same session (after each send and each terminal event)
	// must not blank the git line, so git-info state is only reset when the
	// session actually changes.
	switched := m.currSid != session.ID()

	m.session = session
	m.currSid = session.ID()
	if switched {
		m.resumeSessionQueue(session.ID())
	}
	m.subscribeSession(session.ID())

	state := maps.Collect(session.State().All())

	// reset all session-sourced settings to their defaults (empty), then
	// restore any values present in the session state. The state is the
	// single source of truth: values not stored in the session fall back
	// to the defaults, and are only non-empty when explicitly persisted
	// via setState (e.g. $agent/$model/$env commands, session creation).
	m.currSessTitle = ""
	m.currAgent = ""
	m.currModel = ""
	m.currEnvName = ""
	m.currEnv = ""
	m.currOrigEnv = ""
	m.currDir = ""
	if switched {
		m.gitInfoTextCache = ""
		m.gitStatsEnv = ""
		m.gitStatsAt = time.Time{}
		m.gitStatsPending = false
	}

	if v, ok := state["title"].(string); ok {
		m.currSessTitle = v
	}
	if v, ok := state["agent"].(string); ok {
		m.currAgent = v
	}
	if v, ok := state["model"].(string); ok {
		m.currModel = v
	}
	if v, ok := state["envName"].(string); ok {
		m.currEnvName = v
	}
	if v, ok := state["currEnv"].(string); ok {
		m.currEnv = v
	}
	if v, ok := state["origEnv"].(string); ok {
		m.currOrigEnv = v
	}
	if v, ok := state["srcUri"].(string); ok {
		m.currDir = v
	}
	// Legacy sessions stored initEnv with two shapes: the in-memory session returned
	// from Create holds the original *environ.EnvironCreateOptions struct,
	// while a session loaded from the DB holds a JSON-decoded map.
	// Handle both and extract the source URI.
	if v, ok := state["initEnv"]; ok {
		switch vm := v.(type) {
		case *environ.EnvironCreateOptions:
			m.currDir = vm.SrcUri
		case map[string]any:
			if vd, ok := vm["srcUri"].(string); ok {
				m.currDir = vd
			}
		}
	}

	m.refreshSessionStats()
	return nil
}

func (m *Model) subscribeSession(sid string) {
	if m.AR == nil {
		return
	}
	if m.promptSubSid == sid && m.promptSub != nil {
		return
	}
	if m.promptSub != nil {
		m.promptSub.Close()
	}
	m.promptSubSid = sid
	m.promptSub = m.AR.SubscribeSession(sid)
	sub := m.promptSub
	go func() {
		ticker := time.NewTicker(time.Second / 120)
		defer ticker.Stop()

		var batch sessionUpdatesMsg
		var pending bool
		promptStatuses := make(map[string]vegsession.PromptStatus)
		flush := func() {
			if pending && m.program != nil {
				m.program.Send(batch)
			}
			batch = sessionUpdatesMsg{}
			pending = false
		}
		for {
			select {
			case <-sub.Done():
				return
			case update := <-sub.Updates:
				if !pending {
					batch = sessionUpdatesMsg{sid: sid}
					pending = true
				}
				if update.Event != nil {
					batch.events = append(batch.events, update.Event)
					batch.terminal = batch.terminal || !update.Event.Partial
				}
				if update.Activity != nil {
					activity := *update.Activity
					batch.activity = &activity
				}
				if update.Err != nil {
					batch.errs = append(batch.errs, update.Err)
				}
				if update.Prompt != nil && promptStatuses[update.Prompt.ID] != update.Prompt.Status {
					promptStatuses[update.Prompt.ID] = update.Prompt.Status
					batch.queueDirty = true
				}
			case <-ticker.C:
				flush()
			}
		}
	}()
}

func (m *Model) refreshQueueStateCmd(sid string) tea.Cmd {
	if sid == "" {
		return nil
	}
	m.queueRevision++
	revision := m.queueRevision
	return func() tea.Msg {
		prompts, err := m.AR.GetPromptQueue().ListPrompts(m.R.Ctx, vegsession.ListPromptsRequest{AppName: m.AR.AppName, UserID: consts.VEG_DEFAULT_USER, SessionID: sid})
		return queueStateMsg{sid: sid, revision: revision, prompts: prompts, err: err}
	}
}

func (m *Model) applyQueueState(prompts []*vegsession.Prompt) {
	previousActive := m.activePromptID
	m.queueCount = 0
	m.activePromptID = ""
	for _, prompt := range prompts {
		switch prompt.Status {
		case vegsession.PromptQueued:
			m.queueCount++
		case vegsession.PromptRunning:
			m.activePromptID = prompt.ID
			if m.msg == "prompt queued: "+prompt.ID {
				m.msg = ""
			}
		case vegsession.PromptCompleted, vegsession.PromptFailed:
			if m.msg == "prompt queued: "+prompt.ID {
				m.msg = ""
			}
		}
	}
	// Exec progress is keyed by call ID and only lives for the duration of a
	// running prompt. Drop it once no prompt is active so the map cannot grow
	// without bound across a long session.
	if previousActive != "" && m.activePromptID == "" && m.chat != nil {
		m.chat.toolProgress = nil
	}
}

func (m *Model) applySelectedModel(name string) tea.Cmd {
	m.currModel = name
	m.recomputeCosts()
	return m.setState("model", m.currModel)
}

// applySelectedName sets the agent or environ exactly like the $agent/$env
// commands.
func (m *Model) applySelectedName(title, name string) tea.Cmd {
	switch title {
	case "agent":
		m.currAgent = name
		return m.setState("agent", m.currAgent)
	case "environ":
		m.currEnvName = name
		return m.setState("envName", m.currEnvName)
	}
	return nil
}

func (m *Model) openDialog(spec *dialogs.Spec) {
	var restoreFocus func()
	if view, ok := m.curr.(dialogs.FocusOwner); ok {
		restoreFocus = view.SuspendFocus()
	}
	m.dialogs.Open(spec, dialogs.DialogContext{
		Name:        m.currName,
		IsDark:      m.isDark,
		Help:        m.fullHelpText(),
		CurrModel:   m.currModel,
		Models:      m.modelEntries(),
		CurrAgent:   m.currAgent,
		Agents:      m.agentEntries(),
		CurrEnvName: m.currEnvName,
		Environs:    m.environEntries(),
	}, restoreFocus)
}

// agentEntries lists the configured agents, sorted by name, for the
// agents dialog.
func (m *Model) agentEntries() []string {
	if m.AR == nil {
		return nil
	}
	agentic := m.AR.GetAgenticConfig()
	if agentic == nil {
		return nil
	}
	names := make([]string, 0, len(agentic.Agents))
	for name := range agentic.Agents {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// environEntries lists the configured environs, sorted by name, for the
// envs dialog.
func (m *Model) environEntries() []string {
	if m.AR == nil {
		return nil
	}
	agentic := m.AR.GetAgenticConfig()
	if agentic == nil {
		return nil
	}
	names := make([]string, 0, len(agentic.Environs))
	for name := range agentic.Environs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// modelEntries resolves the configured models with their fetched upstream
// metadata, sorted by name, for the models dialog.
func (m *Model) modelEntries() []dialogs.Entry {
	if m.AR == nil {
		return nil
	}
	agentic := m.AR.GetAgenticConfig()
	if agentic == nil || len(agentic.Models) == 0 {
		return nil
	}
	infos := m.AR.GetModelInfos()
	names := make([]string, 0, len(agentic.Models))
	for name := range agentic.Models {
		names = append(names, name)
	}
	sort.Strings(names)
	entries := make([]dialogs.Entry, 0, len(names))
	for _, name := range names {
		mc := agentic.Models[name]
		id := mc.Id
		if id == "" {
			id = name
		}
		base := strings.TrimRight(strings.TrimSpace(mc.BaseURL), "/")
		var info *models.ModelInfo
		if upstream, ok := infos[base]; ok {
			info = upstream[id]
		}
		entries = append(entries, dialogs.Entry{Name: name, ID: mc.Id, Info: info, Hidden: mc.Hidden})
	}
	return entries
}

func (m *Model) updateRootTitle() {
	if m.session == nil {
		m.currTitle = "nil session"
		return
	}
	state := maps.Collect(m.session.State().All())
	numEvents := m.session.Events().Len()
	numState := len(state)
	title := m.currSessTitle
	if title == "" {
		title = m.currSid
	}
	m.currTitle = fmt.Sprintf("%s  events:%d  state:%d", title, numEvents, numState)
}

package views

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"
	"google.golang.org/adk/v2/session"

	"github.com/verdverm/veg/pkg/agent/services/environ"
)

// envStats is the cached git branch + dagger diff summary for one environ
// version pair. Fetches run as background tea.Cmds (Dagger calls block);
// results are immutable per pair, so the cache never needs invalidation.
type envStats struct {
	branch   string
	addFiles int
	modFiles int
	delFiles int
	addLines int
	delLines int
	err      error
}

// render returns "branch · add/mod/del +add/-del" as bare numbers: the colors
// already say which is which, and files and lines are each joined with "/" and
// separated from one another by a space. With no recorded changes it renders
// the branch alone, which is the case for a freshly created environ (still at
// its genesis tag). Both the session summary and the per-turn summary use this.
func (s *envStats) render() string {
	branch := s.branch
	if branch == "" {
		branch = "-"
	}
	branch = infoGitTagStyle.Render(branch)
	if s.addFiles == 0 && s.modFiles == 0 && s.delFiles == 0 &&
		s.addLines == 0 && s.delLines == 0 {
		return branch
	}
	files := fmt.Sprintf("%s/%s/%s",
		infoFilesAddStyle.Render(strconv.Itoa(s.addFiles)),
		infoFilesModStyle.Render(strconv.Itoa(s.modFiles)),
		infoFilesDelStyle.Render(strconv.Itoa(s.delFiles)),
	)
	lines := fmt.Sprintf("%s/%s",
		infoFilesAddStyle.Render(fmt.Sprintf("+%d", s.addLines)),
		infoFilesDelStyle.Render(fmt.Sprintf("-%d", s.delLines)),
	)
	return branch + " · " + files + " " + lines
}

type envStatsMsg struct {
	key   string
	stats *envStats
}

// envStatsBatchMsg carries the result of one batched database lookup:
// hits are cached, misses fall through to the per-pair Dagger computation.
type envStatsBatchMsg struct {
	hits   []envStatsMsg
	misses []string
}

// gitStatsMsg is the result of one working-tree GitStats call for an
// environ. Results are mutable (the working tree changes under a version), so
// only one is held at a time and it is recomputed rather than cached per pair.
type gitStatsMsg struct {
	envUri string
	stats  *envStats
}

// envStatsKey normalizes the empty prev to the genesis tag so fetch and
// lookup agree on one cache key per version pair.
func envStatsKey(prev, next string) string {
	if prev == "" {
		prev = environ.ReplaceTag(next, "0")
	}
	return prev + "|" + next
}

// fetchEnvStats requests stats for one version pair unless already cached or
// in flight. The Dagger work happens off the UI thread.
func (m *Model) fetchEnvStats(prev, next string) tea.Cmd {
	if next == "" {
		return nil
	}
	key := envStatsKey(prev, next)
	if m.envStatsCache[key] != nil || m.envStatsPending[key] {
		return nil
	}
	m.envStatsPending[key] = true
	return func() tea.Msg {
		ds, err := environ.Client().DiffStats(prev, next)
		if err != nil {
			return envStatsMsg{key: key, stats: &envStats{err: err}}
		}
		return envStatsMsg{key: key, stats: &envStats{
			branch:   ds.Branch,
			addFiles: ds.AddFiles,
			modFiles: ds.ModFiles,
			delFiles: ds.DelFiles,
			addLines: ds.AddLines,
			delLines: ds.DelLines,
		}}
	}
}

// backfillEnvStats resolves all unknown pairs with a single database query
// instead of one lookup per pair. Hits are cached; misses are left for
// fetchEnvStats to compute via Dagger.
func (m *Model) backfillEnvStats(pairs [][2]string) tea.Cmd {
	keys := make([]string, len(pairs))
	for i, p := range pairs {
		key := envStatsKey(p[0], p[1])
		keys[i] = key
		m.envStatsPending[key] = true
		m.envStatsQueried[key] = true
	}
	return func() tea.Msg {
		results := environ.Client().LookupStatsBatch(pairs)
		var msg envStatsBatchMsg
		for i, p := range pairs {
			ds, ok := results[p]
			if !ok {
				msg.misses = append(msg.misses, keys[i])
				continue
			}
			msg.hits = append(msg.hits, envStatsMsg{key: keys[i], stats: &envStats{
				branch:   ds.Branch,
				addFiles: ds.AddFiles,
				modFiles: ds.ModFiles,
				delFiles: ds.DelFiles,
				addLines: ds.AddLines,
				delLines: ds.DelLines,
			}})
		}
		return msg
	}
}

// refreshEnvStats runs on the frame tick: it collects every completed turn's
// version pair. Unknown pairs are resolved with one batched database query;
// remaining misses are computed a few per tick. Pairs only change when the
// environ advances, so this is a cheap map lookup in the steady state.
//
// Only per-turn pairs are handled here. The session-wide line is git-based
// and refreshes through refreshGitStats.
func (m *Model) refreshEnvStats() tea.Cmd {
	if m.session == nil {
		return nil
	}
	events := m.chatEvents()
	if len(events) == 0 {
		return nil
	}

	var pairs [][2]string
	for _, tr := range completedTurns(m, events) {
		pairs = append(pairs, [2]string{
			messageEnv(events, tr.promptIdx, m.currOrigEnv),
			messageEnv(events, tr.endIdx, m.currOrigEnv),
		})
	}

	var unknown [][2]string
	seen := make(map[string]bool)
	for _, p := range pairs {
		if p[1] == "" {
			continue
		}
		key := envStatsKey(p[0], p[1])
		if seen[key] || m.envStatsCache[key] != nil || m.envStatsPending[key] || m.envStatsQueried[key] {
			continue
		}
		seen[key] = true
		unknown = append(unknown, p)
	}
	if len(unknown) > 0 {
		return m.backfillEnvStats(unknown)
	}

	var cmds []tea.Cmd
	for _, p := range pairs {
		if len(cmds) >= 2 {
			break
		}
		if cmd := m.fetchEnvStats(p[0], p[1]); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	return tea.Batch(cmds...)
}

// currentEnv resolves the latest environ version from persisted and
// streaming events, falling back to the last loaded session state.
func (m *Model) currentEnv(events []*session.Event) string {
	return messageEnv(events, len(events)-1, m.currEnv)
}

// envStatsText renders the summary for a version pair, or "" when it is not
// cached yet. Callers keep displaying the previous text and only swap the
// leading icon for a spinner (see gitIconSlot), so the status area never
// flashes a placeholder to announce that it is loading.
func (m *Model) envStatsText(prev, next string) string {
	if s := m.envStatsCache[envStatsKey(prev, next)]; s != nil {
		if s.err != nil {
			return fmt.Sprintf("git-info error: %v", s.err)
		}
		return s.render()
	}
	return ""
}

// turnRange locates one agent turn within the event list: the user prompt
// that started it, the last event before the next prompt, and the last agent
// message (where the per-turn summary line attaches).
type turnRange struct {
	promptIdx    int
	endIdx       int
	lastAgentIdx int
}

// completedTurns returns the turns whose execution has finished. The final
// turn is included only when nothing is processing.
func completedTurns(m *Model, events []*session.Event) []turnRange {
	var prompts []int
	for i, evt := range events {
		if isPromptEvent(evt) {
			prompts = append(prompts, i)
		}
	}
	processing := m.sessionProcessing()
	var turns []turnRange
	for ti, pi := range prompts {
		end := len(events) - 1
		last := ti == len(prompts)-1
		if !last {
			end = prompts[ti+1] - 1
		} else if processing {
			continue
		}
		lastAgent := -1
		for i := pi + 1; i <= end; i++ {
			if events[i].Author != "user" && events[i].Content != nil {
				lastAgent = i
			}
		}
		if lastAgent < 0 {
			continue
		}
		turns = append(turns, turnRange{promptIdx: pi, endIdx: end, lastAgentIdx: lastAgent})
	}
	return turns
}

// isPromptEvent reports whether the event is a user chat prompt (text, not a
// state-delta or function-response event).
func isPromptEvent(evt *session.Event) bool {
	if evt.Author != "user" || evt.Content == nil {
		return false
	}
	hasText := false
	for _, p := range evt.Content.Parts {
		if p == nil {
			continue
		}
		if p.FunctionResponse != nil {
			return false
		}
		if p.Text != "" && !p.Thought {
			hasText = true
		}
	}
	return hasText
}

// sessionGitLine renders the session-wide git line: the working tree inside
// the current environ relative to git HEAD (see environ.GitStats). It is
// git-based rather than Dagger-based so a freshly created environ still
// reports the user's uncommitted work, where Dagger diffs are empty.
//
// Text is the last recorded result (gitInfoTextCache); it never changes to
// announce a recompute. While one is in flight, gitIconSlot renders the spinner
// in place of the git icon, so the text stays exactly as it was.
func (m *Model) sessionGitLine() string {
	return m.gitInfoTextCache
}

// gitIconSlot renders the icon leading a git-info line: the spinner while a
// fetch is in flight, the git icon otherwise. Both occupy the same column, so
// only the icon changes, never the text that follows it.
func (m *Model) gitIconSlot(pending bool) string {
	if pending {
		return m.spinner.View()
	}
	return iconGit
}

// gitStatsRefreshInterval bounds how stale the working-tree numbers may get
// between env version changes. Tool mutations bump the env version and
// trigger an immediate recompute; this interval catches out-of-band changes.
const gitStatsRefreshInterval = 5 * time.Minute

// refreshGitStats recomputes the session-wide git stats when the environ
// version changed or the cached numbers aged past the interval. The WithExec
// runs as a background cmd; only one may be in flight at a time.
func (m *Model) refreshGitStats() tea.Cmd {
	if m.session == nil || m.gitStatsPending {
		return nil
	}
	curr := m.currentEnv(m.chatEvents())
	if curr == "" {
		return nil
	}

	stale := m.gitStatsAt.IsZero() || time.Since(m.gitStatsAt) > gitStatsRefreshInterval
	if m.gitStatsEnv == curr && !stale {
		return nil
	}

	m.gitStatsPending = true
	m.gitStatsEnv = curr
	return func() tea.Msg {
		ds, err := environ.Client().GitStats(curr)
		if err != nil {
			return gitStatsMsg{envUri: curr, stats: &envStats{err: err}}
		}
		return gitStatsMsg{envUri: curr, stats: &envStats{
			branch:   ds.Branch,
			addFiles: ds.AddFiles,
			modFiles: ds.ModFiles,
			delFiles: ds.DelFiles,
			addLines: ds.AddLines,
			delLines: ds.DelLines,
		}}
	}
}

// recordGitStats stores a GitStats result and clears the in-flight flag. A
// result for a superseded environ is dropped without clearing it, so the
// newer request still shows its spinner.
func (m *Model) recordGitStats(msg gitStatsMsg) {
	if msg.envUri != m.gitStatsEnv {
		return
	}
	m.gitStatsPending = false
	m.gitStatsAt = time.Now()

	s := msg.stats
	switch {
	case s == nil:
	// A plain (non-git) environ or one without a git binary is the normal
	// case, not an error: no line.
	case errors.Is(s.err, environ.ErrNotGitRepo), errors.Is(s.err, environ.ErrNoGit):
		m.gitInfoTextCache = ""
	case s.err != nil:
		m.gitInfoTextCache = fmt.Sprintf("git-info error: %v", s.err)
	default:
		m.gitInfoTextCache = s.render()
	}
}

// turnInfoLine renders the per-turn summary for a completed turn with the
// same sticky behaviour as sessionGitLine. Returns "" when no env range is
// resolvable or nothing has ever resolved for that pair.
func (m *Model) turnInfoLine(events []*session.Event, tr turnRange) string {
	prev := messageEnv(events, tr.promptIdx, m.currOrigEnv)
	next := messageEnv(events, tr.endIdx, m.currOrigEnv)
	if next == "" {
		return ""
	}
	key := envStatsKey(prev, next)
	text := m.envStatsText(prev, next)
	if text == "" {
		text = m.turnTextCache[key]
	}
	if text == "" {
		return ""
	}
	m.turnTextCache[key] = text
	return m.gitIconSlot(m.envStatsPending[key]) + " " + text
}

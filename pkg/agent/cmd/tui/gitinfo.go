package tui

import (
	"fmt"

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

// summary renders "branch · (a,m,d) files · (+x,-y) lines".
// With no recorded changes it renders the branch alone, which is the case for
// a freshly created environ (still at its genesis tag).
func (s *envStats) summary() string {
	branch := s.branch
	if branch == "" {
		branch = "-"
	}
	if s.addFiles == 0 && s.modFiles == 0 && s.delFiles == 0 &&
		s.addLines == 0 && s.delLines == 0 {
		return branch
	}
	return fmt.Sprintf("%s · (%d,%d,%d) files · (+%d,-%d) lines",
		branch, s.addFiles, s.modFiles, s.delFiles, s.addLines, s.delLines)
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

// refreshEnvStats runs on the frame tick: it collects the cumulative session
// pair plus every completed turn's pair. Unknown pairs are resolved with one
// batched database query; remaining misses are computed a few per tick.
// Pairs only change when the environ advances, so this is a cheap map lookup
// in the steady state.
func (m *Model) refreshEnvStats() tea.Cmd {
	if m.session == nil {
		return nil
	}
	events := m.chatEvents()
	if len(events) == 0 {
		return nil
	}

	pairs := [][2]string{{m.currOrigEnv, m.currentEnv(events)}}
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
// cached yet. Callers keep displaying the previous text (with a spinner while
// the fetch is in flight) so the status area only changes when a fetch
// produces new text, never to announce that it is loading.
func (m *Model) envStatsText(prev, next string) string {
	if s := m.envStatsCache[envStatsKey(prev, next)]; s != nil {
		if s.err != nil {
			return fmt.Sprintf("git-info error: %v", s.err)
		}
		return s.summary()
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

// gitInfoText returns the cumulative session stats (origEnv -> current) and
// whether a fetch for that pair is in flight. Text is "" when the pair has
// not resolved yet.
func (m *Model) gitInfoText() (text string, pending bool) {
	if m.session == nil {
		return "", false
	}
	events := m.chatEvents()
	if len(events) == 0 {
		return "", false
	}
	curr := m.currentEnv(events)
	if curr == "" {
		return "", false
	}
	key := envStatsKey(m.currOrigEnv, curr)
	return m.envStatsText(m.currOrigEnv, curr), m.envStatsPending[key]
}

// sessionGitLine renders the cumulative git line with a sticky last-known
// text: the cached summary when available, otherwise whatever was last
// displayed, padded with a spinner while a fetch is in flight. With nothing
// to show it returns "" so the slot collapses.
func (m *Model) sessionGitLine() string {
	text, pending := m.gitInfoText()
	if text == "" {
		text = m.gitInfoTextCache
	}
	if text == "" {
		return ""
	}
	m.gitInfoTextCache = text
	if pending {
		text += " " + m.spinner.View()
	}
	return text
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
	if m.envStatsPending[key] {
		text += " " + m.spinner.View()
	}
	return iconGit + " " + text
}

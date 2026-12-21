package session

import "sort"

// SeedSessionIDs are the fixture session ids in the order the store returns
// them, so tests can build routes without hardcoding a uuid.
var SeedSessionIDs = []SessionID{
	"7f3a1c92-4b8e-4d61-9a0c-2e5f8b1d3a41",
	"c41d9e07-2a63-4f18-8b25-6d0e7c9a5b12",
	"1d8b6f45-9c30-4a72-b5e4-0f2a3c6d8e97",
}

// MockStore is the tracer bullet's Service implementation: a fixed fixture set
// behind a mutable-in-memory map, so delete and refresh are real state changes
// with no database.
type MockStore struct {
	order    []SessionID
	sessions map[SessionID]SessionSnapshot

	agents   []string
	models   []string
	environs []string
}

// The names below are the ones this repo configures: agents, models, and
// environs from .veg/*.cue, so the pickers and the list look like the real TUI.
func NewMockStore() *MockStore {
	s := &MockStore{sessions: make(map[SessionID]SessionSnapshot)}

	for _, seed := range seedSessions() {
		s.order = append(s.order, seed.Summary.ID)
		s.sessions[seed.Summary.ID] = seed
	}

	s.agents = []string{"coding", "veggie", "rawdog", "fetch", "hack"}
	s.models = []string{"ds4f", "qwen", "glm", "glm-5.3-flash", "kimi", "primary"}
	s.environs = []string{"agent"}
	return s
}

func (s *MockStore) ListSessions() ([]SessionSummary, error) {
	out := make([]SessionSummary, 0, len(s.order))
	for _, id := range s.order {
		if sess, ok := s.sessions[id]; ok {
			out = append(out, sess.Summary)
		}
	}
	return out, nil
}

func (s *MockStore) GetSession(id SessionID) (SessionSnapshot, error) {
	sess, ok := s.sessions[id]
	if !ok {
		return SessionSnapshot{}, ErrNotFound
	}
	return sess, nil
}

func (s *MockStore) DeleteSession(id SessionID) error {
	if _, ok := s.sessions[id]; !ok {
		return ErrNotFound
	}
	delete(s.sessions, id)
	for i, existing := range s.order {
		if existing == id {
			// copy to avoid aliasing the caller's view of the slice
			order := make([]SessionID, 0, len(s.order)-1)
			order = append(order, s.order[:i]...)
			order = append(order, s.order[i+1:]...)
			s.order = order
			break
		}
	}
	return nil
}

func (s *MockStore) Agents() []string   { return sortedCopy(s.agents) }
func (s *MockStore) Models() []string   { return sortedCopy(s.models) }
func (s *MockStore) Environs() []string { return sortedCopy(s.environs) }

func sortedCopy(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	sort.Strings(out)
	return out
}

// seedSessions is the fixture set. Session ids are the uuid strings the real
// session service hands out. Timestamps are strings on purpose: the store hands
// out render-ready text, so no test can catch a golden drifting on wall-clock
// formatting. State keys mirror the ones SessionCreate writes: agent, model,
// envName, title, srcUri, systemPrompt.
func seedSessions() []SessionSnapshot {
	return []SessionSnapshot{
		{
			Summary: SessionSummary{
				ID: SeedSessionIDs[0], Title: "port the tracer bullet", Agent: "coding",
				Model: "ds4f", EnvName: "agent", Messages: 6, Turns: 2, Events: 41,
				CostUSD: 0.0421, UpdatedAt: "03:04",
			},
			Messages: []Message{
				{Role: "user", Text: "start from the plan and land step 1", At: "03:04"},
				{Role: "assistant", Text: "reading the tracer bullet plan, then scaffolding core", At: "03:04",
					Thinking: "routes first, then the frame"},
				{Role: "tool", Tool: "fs_read", Text: "docs/working/tui-cmd-and-refactor-plan-1-tracerbullet.md", At: "03:05"},
				{Role: "tool", Tool: "fs_write", Text: "pkg/tui/core/route.go", At: "03:05"},
				{Role: "assistant", Text: "route table and resolver are in; chrome next", At: "03:06"},
				{Role: "user", Text: "keep the header measured, never hardcoded", At: "03:07"},
			},
			State: map[string]string{
				"agent": "coding", "model": "ds4f", "envName": "agent",
				"title": "port the tracer bullet", "srcUri": "file:///work",
			},
			Usage: Usage{PromptTokens: 18240, OutputTokens: 921, CachedTokens: 12288, CostUSD: 0.0421},
		},
		{
			Summary: SessionSummary{
				ID: SeedSessionIDs[1], Title: "review stream merge", Agent: "veggie",
				Model: "glm", EnvName: "agent", Messages: 3, Turns: 1, Events: 22,
				CostUSD: 0.0102, UpdatedAt: "02:41",
			},
			Messages: []Message{
				{Role: "user", Text: "walk me through the partial-event merge", At: "02:40"},
				{Role: "assistant", Text: "persisted events first, then partials keyed by ID", At: "02:41"},
				{Role: "assistant", Text: "finalization drops the partial once the author matches", At: "02:41"},
			},
			State: map[string]string{
				"agent": "veggie", "model": "glm", "envName": "agent",
				"title": "review stream merge",
			},
			Usage: Usage{PromptTokens: 5120, OutputTokens: 310, CachedTokens: 4096, CostUSD: 0.0102},
		},
		{
			Summary: SessionSummary{
				ID: SeedSessionIDs[2], Title: "plan the search module", Agent: "rawdog",
				Model: "kimi", EnvName: "agent", Messages: 2, Turns: 1, Events: 9,
				CostUSD: 0.0, UpdatedAt: "01:12",
			},
			Messages: []Message{
				{Role: "user", Text: "what would a real search need?", At: "01:11"},
				{Role: "assistant", Text: "an index behind a narrow interface, and a route per result type", At: "01:12"},
			},
			State: map[string]string{
				"agent": "rawdog", "model": "kimi", "envName": "agent",
				"title": "plan the search module",
			},
			Usage: Usage{},
		},
	}
}

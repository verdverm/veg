package agent

import "sort"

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

// NewMockStore builds the fixture set.
func NewMockStore() *MockStore {
	s := &MockStore{sessions: make(map[SessionID]SessionSnapshot)}

	for _, seed := range seedSessions() {
		s.order = append(s.order, seed.Summary.ID)
		s.sessions[seed.Summary.ID] = seed
	}

	s.agents = []string{"coding_assist", "reviewer", "planner"}
	s.models = []string{"glm-5.3", "gpt-5.2", "claude-opus-4-5"}
	s.environs = []string{"debian13", "go127", "node24"}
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

// ListAgents returns the mock agent fixture rows.
func (s *MockStore) ListAgents() ([]AgentSummary, error) {
	rows := seedAgents()
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows, nil
}

// seedAgents is the agent list fixture: the same names as the selection
// dialogs, with the config fields a real adapter would report.
func seedAgents() []AgentSummary {
	return []AgentSummary{
		{Name: "coding_assist", Model: "glm-5.3", Environ: "debian13", Tools: 8, SubAgents: 0,
			Description: "writes and edits code in the project"},
		{Name: "reviewer", Model: "gpt-5.2", Environ: "go127", Tools: 3, SubAgents: 1,
			Description: "reads diffs and reports findings"},
		{Name: "planner", Model: "claude-opus-4-5", Environ: "node24", Tools: 2, SubAgents: 1,
			Description: "breaks work into steps"},
		{Name: "researcher", Model: "gpt-5.2", Environ: "debian13", Tools: 4, SubAgents: 0,
			Description: "searches docs and summarizes"},
		{Name: "release_bot", Model: "glm-5.3", Environ: "node24", Tools: 5, SubAgents: 1,
			Description: "cuts versions and writes notes"},
		{Name: "doc_writer", Model: "claude-opus-4-5", Environ: "go127", Tools: 3, SubAgents: 0,
			Description: "keeps markdown in sync with code"},
		{Name: "tester", Model: "gpt-5.2", Environ: "debian13", Tools: 6, SubAgents: 0,
			Description: "writes and runs tests"},
		{Name: "triager", Model: "glm-5.3", Environ: "go127", Tools: 2, SubAgents: 0,
			Description: "sorts issues into buckets"},
		{Name: "migrator", Model: "claude-opus-4-5", Environ: "node24", Tools: 4, SubAgents: 0,
			Description: "applies mechanical code migrations"},
		{Name: "reviewer_senior", Model: "gpt-5.2", Environ: "go127", Tools: 3, SubAgents: 2,
			Description: "second-pass review for risky changes"},
	}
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

// seedSessions is the lorem fixture set. Timestamps are strings on purpose: the
// store hands out render-ready text, so no test can catch a golden drifting on
// wall-clock formatting.
func seedSessions() []SessionSnapshot {
	return []SessionSnapshot{
		{
			Summary: SessionSummary{
				ID: "mock-1", Title: "port the tracer bullet", Agent: "coding_assist",
				Model: "glm-5.3", EnvName: "debian13", Messages: 6, CostUSD: 0.0421,
				UpdatedAt: "03:04",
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
				"agent": "coding_assist", "model": "glm-5.3", "envName": "debian13",
				"srcUri": "file:///work",
			},
			Usage: Usage{PromptTokens: 18240, OutputTokens: 921, CachedTokens: 12288, CostUSD: 0.0421},
		},
		{
			Summary: SessionSummary{
				ID: "mock-2", Title: "review stream merge", Agent: "reviewer",
				Model: "gpt-5.2", EnvName: "go127", Messages: 3, CostUSD: 0.0102,
				UpdatedAt: "02:41",
			},
			Messages: []Message{
				{Role: "user", Text: "walk me through the partial-event merge", At: "02:40"},
				{Role: "assistant", Text: "persisted events first, then partials keyed by ID", At: "02:41"},
				{Role: "assistant", Text: "finalization drops the partial once the author matches", At: "02:41"},
			},
			State: map[string]string{"agent": "reviewer", "model": "gpt-5.2", "envName": "go127"},
			Usage: Usage{PromptTokens: 5120, OutputTokens: 310, CachedTokens: 4096, CostUSD: 0.0102},
		},
		{
			Summary: SessionSummary{
				ID: "mock-3", Title: "plan the search module", Agent: "planner",
				Model: "claude-opus-4-5", EnvName: "node24", Messages: 2, CostUSD: 0.0,
				UpdatedAt: "01:12",
			},
			Messages: []Message{
				{Role: "user", Text: "what would a real search need?", At: "01:11"},
				{Role: "assistant", Text: "an index behind a narrow interface, and a route per result type", At: "01:12"},
			},
			State: map[string]string{"agent": "planner", "model": "claude-opus-4-5", "envName": "node24"},
			Usage: Usage{},
		},
	}
}

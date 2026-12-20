package agent

import "errors"

// DTOs shaped like the later real adapter's, so phase 2 is a swap of the
// implementation rather than a rewrite of the pages. Everything below is mock
// data: fixed IDs, fixed timestamps, no time.Now, no runtime.

// SessionID identifies a session across pages, the store, and the router param.
type SessionID string

// SessionSummary is the row shape the sessions table renders.
type SessionSummary struct {
	ID        SessionID
	Title     string
	Agent     string
	Model     string
	EnvName   string
	Messages  int
	CostUSD   float64
	UpdatedAt string
}

// AgentSummary is the row shape the agent list table renders.
type AgentSummary struct {
	Name        string
	Model       string
	Environ     string
	Tools       int
	SubAgents   int
	Description string
}

// SessionSnapshot is the immutable-per-load view a chat or info page renders.
type SessionSnapshot struct {
	Summary  SessionSummary
	Messages []Message
	State    map[string]string
	Usage    Usage
}

// Message is one chat history line.
type Message struct {
	Role     string
	Text     string
	At       string
	Tool     string
	Thinking string
}

// Usage is the mock usage/cost block.
type Usage struct {
	PromptTokens int
	OutputTokens int
	CachedTokens int
	CostUSD      float64
}

// ErrNotFound is returned by the store for unknown session IDs.
var ErrNotFound = errors.New("mock session not found")

// Service is the narrow interface the agent module needs. The tracer bullet
// wires MockStore; a later phase wires an adapter over the real runtime without
// touching a page.
type Service interface {
	ListSessions() ([]SessionSummary, error)
	// ListAgents backs the agent list page.
	ListAgents() ([]AgentSummary, error)
	GetSession(SessionID) (SessionSnapshot, error)
	DeleteSession(SessionID) error
	// Agents, Models, Environs back the mock selection dialogs.
	Agents() []string
	Models() []string
	Environs() []string
}

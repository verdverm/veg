package session

import (
	"fmt"
	"iter"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/adk/v2/session"

	"github.com/verdverm/veg/pkg/agent/policy"
)

// TODO localSession is identical to session.session. Move to sessioninternal
type localSession struct {
	appName   string
	userID    string
	sessionID string

	// opMu serializes database operations and refreshes for this session.
	opMu sync.Mutex
	// mu guards all mutable fields.
	mu        sync.RWMutex
	events    []*session.Event
	state     map[string]any
	updatedAt time.Time
	// account owns the session's usage. It is updated once per accepted
	// event, after the commit succeeds, and read back as a snapshot. The
	// pointer is only assigned under s.mu (appendEvent, replace).
	account *policy.Account
}

// Usage reports the session's accumulated usage. The account pointer is guarded
// by s.mu: it is allocated on first use by whichever goroutine appends first,
// and callbacks read it from other goroutines.
func (s *localSession) Usage() policy.Usage {
	s.mu.RLock()
	account := s.account
	s.mu.RUnlock()
	if account == nil {
		return policy.Usage{Session: policy.ScopeUsage{ToolCalls: map[string]int{}}, Turn: policy.ScopeUsage{ToolCalls: map[string]int{}}}
	}
	return account.Snapshot()
}

func (s *localSession) ID() string {
	return s.sessionID
}

func (s *localSession) AppName() string {
	return s.appName
}

func (s *localSession) UserID() string {
	return s.userID
}

func (s *localSession) State() session.State {
	return &state{
		mu:    &s.mu,
		state: s.state,
	}
}

func (s *localSession) EventsSnapshot() []*session.Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.events)
}

func (s *localSession) Events() session.Events {
	return events(s.EventsSnapshot())
}

func (s *localSession) LastUpdateTime() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.updatedAt.UTC()
}

// replace swaps the whole event set (load, clone, splice) and recomputes usage
// from it. A handle whose events were never loaded (nil) keeps whatever
// accounting it already had: zero usage for a session with history is a wrong
// number, not a safe default.
func (s *localSession) replace(state map[string]any, events []*session.Event, updatedAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = state
	s.updatedAt = updatedAt
	if events == nil {
		return
	}
	s.events = events
	if s.account == nil {
		s.account = policy.NewAccount()
	}
	s.account.Rebuild(events)
}

// sessionView exposes a filtered event history without copying any mutable
// session state. All other operations delegate to the canonical localSession.
type sessionView struct {
	core            *localSession
	after           time.Time
	numRecentEvents int
}

func (v *sessionView) ID() string                { return v.core.ID() }
func (v *sessionView) AppName() string           { return v.core.AppName() }
func (v *sessionView) UserID() string            { return v.core.UserID() }
func (v *sessionView) State() session.State      { return v.core.State() }
func (v *sessionView) LastUpdateTime() time.Time { return v.core.LastUpdateTime() }

// Usage forwards to the canonical session: the view only narrows events, so
// accounting must read the same on any handle the service hands out.
func (v *sessionView) Usage() policy.Usage { return v.core.Usage() }

func (v *sessionView) Events() session.Events {
	all := v.core.Events()
	filtered := make([]*session.Event, 0, all.Len())
	for event := range all.All() {
		if v.after.IsZero() || !event.Timestamp.Before(v.after) {
			filtered = append(filtered, event)
		}
	}
	if v.numRecentEvents > 0 && len(filtered) > v.numRecentEvents {
		filtered = filtered[len(filtered)-v.numRecentEvents:]
	}
	return events(filtered)
}

// usageReader is the Usage() contract every session handle must satisfy, so a
// callback holding any of them can read accounting instead of seeing zero.
type usageReader interface {
	Usage() policy.Usage
}

var (
	_ session.Session = (*sessionView)(nil)
	_ usageReader     = (*localSession)(nil)
	_ usageReader     = (*sessionView)(nil)
)

func (s *localSession) appendEvent(event *session.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// trimTempDeltaState filters the event's temp state delta in place and
	// returns the same pointer, so there is one event, not two.
	trimTempDeltaState(event)
	if err := updateSessionState(s, event); err != nil {
		return fmt.Errorf("failed to update localSession state: %w", err)
	}

	s.events = append(s.events, event)
	s.updatedAt = event.Timestamp
	// Count the event exactly once, and only now that it was accepted and
	// persisted: the AppendEvent boundary is the one owner of accounting.
	if s.account == nil {
		s.account = policy.NewAccount()
		s.account.Rebuild(s.events[:len(s.events)-1])
	}
	s.account.Observe(event)
	return nil
}

type events []*session.Event

func (e events) All() iter.Seq[*session.Event] {
	return func(yield func(*session.Event) bool) {
		for _, event := range e {
			if !yield(event) {
				return
			}
		}
	}
}

func (e events) Len() int {
	return len(e)
}

func (e events) At(i int) *session.Event {
	if i >= 0 && i < len(e) {
		return e[i]
	}
	return nil
}

type state struct {
	mu    *sync.RWMutex
	state map[string]any
}

func (s *state) Get(key string) (any, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	val, ok := s.state[key]
	if !ok {
		return nil, session.ErrStateKeyNotExist
	}

	return val, nil
}

func (s *state) All() iter.Seq2[string, any] {
	return func(yield func(key string, val any) bool) {
		s.mu.RLock()

		for k, v := range s.state {
			s.mu.RUnlock()
			if !yield(k, v) {
				return
			}
			s.mu.RLock()
		}

		s.mu.RUnlock()
	}
}

func (s *state) Set(key string, value any) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if value == nil {
		delete(s.state, key)
	} else {
		s.state[key] = value
	}
	return nil
}

// TrimTempDeltaState removes temporary state delta keys from the event.
func trimTempDeltaState(event *session.Event) *session.Event {
	if len(event.Actions.StateDelta) == 0 {
		return event
	}

	// Iterate over the map and build a new one with the keys we want to keep.
	filteredStateDelta := make(map[string]any)
	for key, value := range event.Actions.StateDelta {
		if !strings.HasPrefix(key, session.KeyPrefixTemp) {
			filteredStateDelta[key] = value
		}
	}

	// Replace the old map with the newly filtered one.
	event.Actions.StateDelta = filteredStateDelta

	return event
}

// updateSessionState updates the session state based on the event state delta.
func updateSessionState(sess *localSession, event *session.Event) error {
	if event.Actions.StateDelta == nil {
		return nil // Nothing to do
	}

	// Ensure the session state map is initialized
	if sess.state == nil {
		sess.state = make(map[string]any)
	}

	for key, value := range event.Actions.StateDelta {
		if strings.HasPrefix(key, session.KeyPrefixTemp) {
			continue
		}
		if value == nil {
			delete(sess.state, key)
			continue
		}
		if s, ok := value.(string); ok && s == "" {
			delete(sess.state, key)
			continue
		}
		sess.state[key] = value
	}

	return nil
}

var (
	_ session.Session = (*localSession)(nil)
	_ session.Events  = (*events)(nil)
	_ session.State   = (*state)(nil)
)

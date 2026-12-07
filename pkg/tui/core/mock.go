package core

// Mock event source: the background-work pattern (goroutine + buffered channel
// + ticker flush + p.Send) with zero runtime, DB, or Dagger dependencies. It is
// the seam later phases replace with a real subscription, so receivers should
// treat these messages exactly as they would real ones: revision-guarded and
// batched.

import (
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

// MockEvent is one fake background event.
type MockEvent struct {
	Seq   int
	Text  string
	At    time.Time
	Final bool
}

// MockEventsMsg is a batch of mock events, delivered from the source's
// goroutine. Revision lets a receiver drop batches from a superseded source —
// the same guard real subscriptions use with session IDs.
type MockEventsMsg struct {
	Revision uint64
	Events   []MockEvent
	Done     bool
}

// Sender is the destination for background messages (*tea.Program satisfies
// it; tests can pass a recording double).
type Sender interface {
	Send(tea.Msg)
}

// MockEventSource pumps a deterministic event sequence into a Sender.
type MockEventSource struct {
	revision uint64
	events   []MockEvent
	interval time.Duration
	batch    time.Duration

	mu     sync.Mutex
	stop   chan struct{}
	closed bool
}

// NewMockEventSource builds a source over the given events. interval is the gap
// between events, batch how long they accumulate before a flush.
func NewMockEventSource(revision uint64, events []MockEvent, interval, batch time.Duration) *MockEventSource {
	return &MockEventSource{
		revision: revision,
		events:   events,
		interval: interval,
		batch:    batch,
		stop:     make(chan struct{}),
	}
}

// Revision reports the tag every batch carries.
func (s *MockEventSource) Revision() uint64 { return s.revision }

// Start launches the producer goroutine. It only ever calls dst.Send; it never
// touches model state.
func (s *MockEventSource) Start(dst Sender) {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return
	}
	go s.run(dst)
}

// Close stops the producer. Safe to call more than once.
func (s *MockEventSource) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	close(s.stop)
}

func (s *MockEventSource) run(dst Sender) {
	if s.interval <= 0 || len(s.events) == 0 {
		return
	}
	batchGap := s.batch
	if batchGap <= 0 {
		batchGap = s.interval
	}

	out := make(chan MockEvent, len(s.events))
	go func() {
		defer close(out)
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for _, ev := range s.events {
			select {
			case <-s.stop:
				return
			case <-ticker.C:
				out <- ev
			}
		}
	}()

	flush := time.NewTicker(batchGap)
	defer flush.Stop()

	var batch []MockEvent
	send := func(done bool) {
		if len(batch) == 0 {
			return
		}
		dst.Send(MockEventsMsg{Revision: s.revision, Events: batch, Done: done})
		batch = nil
	}

	for {
		select {
		case <-s.stop:
			return
		case ev, ok := <-out:
			if !ok {
				send(true)
				return
			}
			batch = append(batch, ev)
		case <-flush.C:
			send(false)
		}
	}
}

// MockEvents is the lorem fixture set: shaped like agent activity so pages and
// the status bar exercise the real message path. Times are derived from a fixed
// base, never time.Now, so goldens stay stable.
func MockEvents() []MockEvent {
	lines := []string{
		"connected to mock runtime",
		"planning: read the tracer bullet spec",
		"tool fs_read docs/working/tui-cmd-and-refactor-plan-1-tracerbullet.md",
		"tool fs_write pkg/tui/shell/app.go",
		"streaming response chunk",
		"turn complete, 4 events",
	}
	base := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	events := make([]MockEvent, 0, len(lines))
	for i, line := range lines {
		events = append(events, MockEvent{
			Seq:   i + 1,
			Text:  line,
			At:    base.Add(time.Duration(i) * time.Second),
			Final: i == len(lines)-1,
		})
	}
	return events
}

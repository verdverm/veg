package runtime

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	agentconfig "github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/common"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
	"google.golang.org/adk/v2/session"
)

// stubSessionSvc lets NewRuntime run without DB migrations.
type stubSessionSvc struct {
	session.Service
}

func TestFailureRestartsPromptNotifiedDuringRun(t *testing.T) {
	// The first claim fails execution (invalid payload). A notification that
	// arrived during execution starts a fresh claim for the newly queued row.
	q := &stubPromptQueue{
		claims: [][]*vegsession.Prompt{
			{{AppName: "app", UserID: "u", SessionID: "s1", Payload: []byte("not-json")}},
			{{AppName: "app", UserID: "u", SessionID: "s1", Payload: []byte("not-json")}},
		},
	}
	r := newPromptTestRuntime(q)
	r.sessions["s1"] = &common.Session{Sid: "s1", PromptRunning: true, PromptPending: true}
	r.runPrompts(context.Background(), "s1")

	q.mu.Lock()
	defer q.mu.Unlock()
	if q.claimN != 2 {
		t.Fatalf("claimed %d batches, want 2 (pending notification was lost)", q.claimN)
	}
	if len(q.failed) != 2 {
		t.Fatalf("failed prompts = %d, want 2", len(q.failed))
	}
	if s := r.sessions["s1"]; s.PromptRunning || s.PromptPending {
		t.Fatalf("queue flags left set after restarted drain: %+v", s)
	}
}

func TestFailureWithoutPendingDoesNotRestart(t *testing.T) {
	q := &stubPromptQueue{claims: [][]*vegsession.Prompt{
		{{AppName: "app", UserID: "u", SessionID: "s1", Payload: []byte("not-json")}},
		{{AppName: "app", UserID: "u", SessionID: "s1", Payload: []byte(`{"text":"older"}`)}},
	}}
	r := newPromptTestRuntime(q)
	r.sessions["s1"] = &common.Session{Sid: "s1", PromptRunning: true}
	r.runPrompts(context.Background(), "s1")

	q.mu.Lock()
	defer q.mu.Unlock()
	if q.claimN != 1 {
		t.Fatalf("claimed %d batches, want 1 (older queued work was resumed)", q.claimN)
	}
}

func TestClaimErrorWithPendingDoesNotRestart(t *testing.T) {
	q := &stubPromptQueue{claimErr: errors.New("claim failed")}
	r := newPromptTestRuntime(q)
	r.sessions["s1"] = &common.Session{Sid: "s1", PromptRunning: true, PromptPending: true}
	r.runPrompts(context.Background(), "s1")

	q.mu.Lock()
	n := len(q.claimed)
	q.mu.Unlock()
	if n != 1 {
		t.Fatalf("claim calls = %d, want 1 (must not re-spawn on claim error)", n)
	}
	s := r.sessions["s1"]
	if s.PromptRunning || s.PromptPending {
		t.Fatalf("flags left set after claim error: %+v", s)
	}
}

func TestNewRuntimeDoesNotRecoverOrResume(t *testing.T) {
	ctx := context.Background()
	base, err := vegsession.NewSessionService(sqlite.Open(filepath.Join(t.TempDir(), "t.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := vegsession.AutoMigrate(base); err != nil {
		t.Fatal(err)
	}
	pq := base.(vegsession.PromptQueue)
	if _, err := base.Create(ctx, &session.CreateRequest{AppName: "app", UserID: "u", SessionID: "s1"}); err != nil {
		t.Fatal(err)
	}
	for i, status := range []vegsession.PromptStatus{vegsession.PromptQueued, vegsession.PromptRunning} {
		p, err := pq.EnqueuePrompt(ctx, vegsession.EnqueuePromptRequest{
			AppName: "app", UserID: "u", SessionID: "s1", Payload: map[string]any{"text": "hi"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if status == vegsession.PromptRunning {
			if _, err := pq.ClaimNextPrompts(ctx, vegsession.ClaimPromptRequest{AppName: "app", SessionID: "s1"}); err != nil {
				t.Fatal(err)
			}
		}
		_ = p
		_ = i
	}
	before, err := pq.ListPrompts(ctx, vegsession.ListPromptsRequest{AppName: "app", SessionID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	ar, err := NewRuntime(Params{SessionSvc: base, PromptQueue: pq})
	if err != nil {
		t.Fatal(err)
	}
	defer ar.Close()
	after, err := pq.ListPrompts(ctx, vegsession.ListPromptsRequest{AppName: "app", SessionID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != len(after) {
		t.Fatalf("prompt count changed: %d -> %d", len(before), len(after))
	}
	for i := range before {
		if before[i].Status != after[i].Status {
			t.Fatalf("prompt %d status mutated by NewRuntime: %s -> %s", i, before[i].Status, after[i].Status)
		}
	}
}

func TestSetupModelsKeysByConfigMapName(t *testing.T) {
	cfg := agentconfig.NewConfig()
	cfg.Models["fallback-name"] = agentconfig.Model{Name: "fallback-name", Id: "m-id", Provider: "openai", BaseURL: "http://127.0.0.1:1/v1"}
	ar, err := NewRuntime(Params{SessionSvc: stubSessionSvc{}, PromptQueue: &stubPromptQueue{}, Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	if err := ar.SetupModels(); err != nil {
		t.Fatal(err)
	}
	if ar.Models["fallback-name"] == nil {
		t.Fatalf("model not keyed by cfg.Models key: %v", ar.Models)
	}
}

// stubPromptQueue is an in-memory PromptQueue for unit tests.
type stubPromptQueue struct {
	vegsession.PromptQueue
	mu       sync.Mutex
	claims   [][]*vegsession.Prompt
	claimErr error
	claimN   int
	recover  []*vegsession.Prompt
	recErr   error
	queued   []vegsession.PromptSession
	queueErr error
	claimed  []vegsession.ClaimPromptRequest
	failed   []vegsession.FailPromptRequest
	recovs   int
	lists    int
	done     chan struct{}
}

func (q *stubPromptQueue) ClaimNextPrompts(_ context.Context, req vegsession.ClaimPromptRequest) ([]*vegsession.Prompt, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.claimed = append(q.claimed, req)
	if q.claimErr != nil {
		return nil, q.claimErr
	}
	if q.claimN >= len(q.claims) {
		return nil, nil
	}
	got := q.claims[q.claimN]
	q.claimN++
	return got, nil
}

func (q *stubPromptQueue) RecoverRunningPrompts(context.Context, vegsession.RecoverPromptsRequest) ([]*vegsession.Prompt, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.recovs++
	return q.recover, q.recErr
}

func (q *stubPromptQueue) FailPrompt(_ context.Context, req vegsession.FailPromptRequest) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.failed = append(q.failed, req)
	return nil
}

func (q *stubPromptQueue) CompletePrompt(_ context.Context, req vegsession.CompletePromptRequest) error {
	return nil
}

func newPromptTestRuntime(queue vegsession.PromptQueue) *Runtime {
	return &Runtime{
		AppName:     "app",
		Ctx:         context.Background(),
		PromptQueue: queue,
		sessions:    make(map[string]*common.Session),
		promptSubs:  make(map[string]map[*PromptSubscription]struct{}),
	}
}

func TestPromptSubscriptionLifecycle(t *testing.T) {
	sub := &PromptSubscription{Updates: make(chan PromptUpdate, 1), done: make(chan struct{})}
	sub.Close()
	sub.Close() // idempotent
	select {
	case <-sub.Done():
	default:
		t.Fatal("Done() not closed after Close()")
	}
}

func TestSubscribeAndPublishPrompt(t *testing.T) {
	r := newPromptTestRuntime(&stubPromptQueue{})
	sub := r.SubscribeSession("s1")
	r.publishPrompt("s1", PromptUpdate{Err: errors.New("boom")})
	select {
	case got := <-sub.Updates:
		if got.Err == nil {
			t.Fatalf("update lost its error: %+v", got)
		}
	default:
		t.Fatal("update not delivered")
	}
	// Publishing to a session with no subscribers must not block or panic.
	r.publishPrompt("nobody", PromptUpdate{})
	sub.Close()
}

func TestGetSetSession(t *testing.T) {
	r := newPromptTestRuntime(&stubPromptQueue{})
	if _, ok := r.GetSession("s1"); ok {
		t.Fatal("unknown session reported as found")
	}
	s := &common.Session{Sid: "s1"}
	r.SetSession(s)
	got, ok := r.GetSession("s1")
	if !ok || got != s {
		t.Fatalf("GetSession = %v %v", got, ok)
	}
}

// NotifyPrompt starts one prompt loop per session; an empty queue drains the
// loop and clears PromptRunning.
func TestNotifyPromptDrainsQueueAndRequeuesPending(t *testing.T) {
	q := &stubPromptQueue{}
	r := newPromptTestRuntime(q)
	r.sessions["s1"] = &common.Session{Sid: "s1"}
	r.NotifyPrompt("s1")

	deadline := time.After(5 * time.Second)
	for {
		r.sessionsMx.RLock()
		s := r.sessions["s1"]
		running := s != nil && s.PromptRunning
		r.sessionsMx.RUnlock()
		if !running {
			break
		}
		select {
		case <-deadline:
			t.Fatal("prompt loop did not finish")
		case <-time.After(time.Millisecond):
		}
	}
	q.mu.Lock()
	n := len(q.claimed)
	q.mu.Unlock()
	if n == 0 {
		t.Fatal("queue was never claimed from")
	}

	// An empty session id is ignored and creates no session state.
	r.NotifyPrompt("")
	if _, ok := r.GetSession(""); ok {
		t.Fatal("empty session id created state")
	}
}

func TestNotifyPromptClaimErrorPublishesAndStops(t *testing.T) {
	q := &stubPromptQueue{claimErr: errors.New("claim failed")}
	r := newPromptTestRuntime(q)
	sub := r.SubscribeSession("s1")
	defer sub.Close()
	r.NotifyPrompt("s1")

	select {
	case got := <-sub.Updates:
		if got.Err == nil {
			t.Fatalf("claim error not published: %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("claim error was not published")
	}
	deadline := time.After(5 * time.Second)
	for {
		r.sessionsMx.RLock()
		s := r.sessions["s1"]
		running := s != nil && s.PromptRunning
		r.sessionsMx.RUnlock()
		if !running {
			break
		}
		select {
		case <-deadline:
			t.Fatal("loop did not stop after a claim error")
		case <-time.After(time.Millisecond):
		}
	}
}

func TestInterruptPrompt(t *testing.T) {
	r := newPromptTestRuntime(&stubPromptQueue{})
	if err := r.InterruptPrompt("s1"); err == nil {
		t.Fatal("interrupting an unknown session succeeded")
	}
	cancelled := false
	r.sessions["s1"] = &common.Session{Sid: "s1", StopFunc: func() { cancelled = true }}
	if err := r.InterruptPrompt("s1"); err != nil {
		t.Fatal(err)
	}
	if !cancelled {
		t.Fatal("StopFunc was not called")
	}
}

func TestFinishPromptsRequeuesPending(t *testing.T) {
	// Nothing pending: the loop state is cleared and the queue is untouched.
	q := &stubPromptQueue{}
	r := newPromptTestRuntime(q)
	r.sessions["s1"] = &common.Session{Sid: "s1", PromptRunning: true}
	r.finishPrompts("s1", true)
	r.sessionsMx.RLock()
	s := r.sessions["s1"]
	r.sessionsMx.RUnlock()
	if s.PromptRunning || s.PromptPending {
		t.Fatalf("finishPrompts left flags set: %+v", s)
	}
	q.mu.Lock()
	n := len(q.claimed)
	q.mu.Unlock()
	if n != 0 {
		t.Fatalf("finishPrompts requeued with nothing pending: %d claims", n)
	}

	// A pending notification is requeued: the loop claims again.
	q = &stubPromptQueue{claimErr: errors.New("stop")}
	r = newPromptTestRuntime(q)
	r.sessions["s2"] = &common.Session{Sid: "s2", PromptRunning: true, PromptPending: true}
	r.finishPrompts("s2", true)
	deadline := time.After(5 * time.Second)
	for {
		q.mu.Lock()
		n := len(q.claimed)
		q.mu.Unlock()
		if n > 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("pending prompt was not requeued")
		case <-time.After(time.Millisecond):
		}
	}
}

func TestRecoverPrompts(t *testing.T) {
	q := &stubPromptQueue{recErr: errors.New("nope")}
	r := newPromptTestRuntime(q)
	if err := r.RecoverPrompts(context.Background()); err == nil {
		t.Fatal("recover error was swallowed")
	}

	// A recovered prompt finalizes the calls of its session, so this needs a
	// session service and a session the recovery can read back.
	base, prompt := newInterruptedCallsTestRuntime(t)
	q = &stubPromptQueue{recover: []*vegsession.Prompt{prompt}}
	r = newPromptTestRuntime(q)
	r.S = base.S
	sub := r.SubscribeSession(prompt.SessionID)
	defer sub.Close()
	if err := r.RecoverPrompts(context.Background()); err != nil {
		t.Fatal(err)
	}
	q.mu.Lock()
	recovs := q.recovs
	q.mu.Unlock()
	if recovs != 1 {
		t.Fatalf("recover calls = %d, want 1", recovs)
	}
	// One update for the prompt itself and one for the finalized calls.
	if len(sub.Updates) == 0 {
		t.Fatal("recovered prompt was not published")
	}
}

func TestResumeSessionQueueDoesNotRunAllSessions(t *testing.T) {
	q := &stubPromptQueue{claimErr: errors.New("stop")}
	r := newPromptTestRuntime(q)
	// Zero claims until an explicit per-session resume is requested.
	q.mu.Lock()
	n := len(q.claimed)
	q.mu.Unlock()
	if n != 0 {
		t.Fatalf("unexpected claims before resume: %d", n)
	}
	r.ResumeSessionQueue("s1")
	deadline := time.After(5 * time.Second)
	for {
		q.mu.Lock()
		n := len(q.claimed)
		q.mu.Unlock()
		if n > 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("explicitly resumed session was not claimed")
		case <-time.After(time.Millisecond):
		}
	}
	q.mu.Lock()
	for _, c := range q.claimed {
		if c.SessionID != "s1" {
			t.Fatalf("resumed unexpected session %q", c.SessionID)
		}
	}
	q.mu.Unlock()
}

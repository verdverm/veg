# Server-owned prompt queues and safe interruption

Proposed implementation plan with illustrative diffs. No implementation files have been changed.

## Required behavior

- Prompts are persisted in the database, never queued only in the TUI.
- The server owns queue claiming, execution, interruption, retry/recovery, and completion.
- Each session has a logical FIFO. Prompts for one session run sequentially.
- Different sessions run agents concurrently, including while the user is viewing another session.
- Switching TUI sessions never cancels, pauses, or blocks an agent.
- `ctrl+x` interrupts only the selected session's active prompt and preserves its queued prompts.
- Interrupted function calls receive terminal function responses before the next prompt or model request.
- Queue state survives TUI exit and is recoverable after server restart.

## 1. Add a database-backed prompt queue

New file: `pkg/agent/services/session/storage_prompt.go`

```go
package session

import "time"

type PromptStatus string

const (
    PromptQueued    PromptStatus = "queued"
    PromptRunning   PromptStatus = "running"
    PromptCompleted PromptStatus = "completed"
    PromptFailed    PromptStatus = "failed"
)

// storagePrompt is the durable queue record. Payload contains the immutable
// ChatPayload settings captured when the user submitted the prompt.
type storagePrompt struct {
    ID        string `gorm:"primaryKey"`
    AppName   string `gorm:"primaryKey"`
    UserID    string `gorm:"primaryKey"`
    SessionID string `gorm:"primaryKey;index:idx_prompt_queue,priority:1"`

    Sequence int64       `gorm:"index:idx_prompt_queue,priority:2"`
    Status   PromptStatus `gorm:"index:idx_prompt_claim"`
    Payload  dynamicJSON

    WorkerID  string `gorm:"index:idx_prompt_claim"`
    LeaseUntil *time.Time `gorm:"index:idx_prompt_claim"`

    CreatedAt   time.Time
    StartedAt   *time.Time
    CompletedAt *time.Time
    Error       string
}
```

The composite uniqueness constraint must include `(app_name, user_id, session_id, sequence)`. Sequence allocation and insertion must happen in one transaction. A database-generated autoincrement key plus a stable `created_at, id` ordering is also acceptable, but no ordering field may be assigned outside the insertion transaction.

### Migration

File: `pkg/agent/services/session/service.go`

```diff
 func AutoMigrate(service session.Service) error {
@@
-    // existing session, event, and state migrations
+    // existing session, event, and state migrations
+    if err := db.AutoMigrate(&storagePrompt{}); err != nil {
+        return fmt.Errorf("failed to migrate prompt queue: %w", err)
+    }
 }
```

The exact edit must follow the current migration structure rather than duplicating migration setup.

## 2. Add durable queue operations to the session service

Extend the session service with application-level queue operations. These are veg operations, not ADK `session.Service` methods, so use a veg-owned interface rather than modifying the upstream ADK interface.

New file: `pkg/agent/services/session/prompt_queue.go`

```go
type Prompt struct {
    ID        string
    SessionID string
    Payload   json.RawMessage
    Status    PromptStatus
    Error     string
}

type PromptQueue interface {
    EnqueuePrompt(ctx context.Context, req EnqueuePromptRequest) (*Prompt, error)
    ClaimNextPrompt(ctx context.Context, req ClaimPromptRequest) (*Prompt, error)
    CompletePrompt(ctx context.Context, req CompletePromptRequest) error
    FailPrompt(ctx context.Context, req FailPromptRequest) error
    ListPrompts(ctx context.Context, req ListPromptsRequest) ([]*Prompt, error)
    RecoverExpiredPrompts(ctx context.Context, req RecoverPromptsRequest) error
}
```

### Enqueue

`EnqueuePrompt` must:

1. Validate that the target session exists.
2. Capture the complete prompt payload, including agent/model/environment settings.
3. Allocate the next sequence in the same transaction as the insert.
4. Store status `queued`.
5. Return the durable record.

Illustrative transaction shape:

```diff
+err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
+    var last storagePrompt
+    if err := tx.Where(
+        "app_name = ? AND user_id = ? AND session_id = ?",
+        req.AppName, req.UserID, req.SessionID,
+    ).Order("sequence DESC").Limit(1).Find(&last).Error; err != nil {
+        return err
+    }
+
+    record := storagePrompt{
+        ID:        uuid.NewString(),
+        AppName:   req.AppName,
+        UserID:    req.UserID,
+        SessionID: req.SessionID,
+        Sequence:  last.Sequence + 1,
+        Status:    PromptQueued,
+        Payload:   req.Payload,
+        CreatedAt: time.Now().UTC(),
+    }
+    return tx.Create(&record).Error
+})
```

For databases that permit concurrent queue insertion, use a transaction isolation/locking strategy that prevents duplicate sequence values. A retry on the uniqueness constraint is required where the selected database cannot lock a nonexistent max row.

### Claim

`ClaimNextPrompt` must atomically select the oldest queued prompt and change it to `running`. Selection and update must not be separate unlocked operations.

Required semantics:

```sql
-- Conceptual operation; use the appropriate supported SQL for each backend.
SELECT oldest queued prompt FOR UPDATE;
UPDATE it SET status = 'running', worker_id = ?, lease_until = ?;
COMMIT;
```

A compare-and-swap update must verify that the claimed row is still `queued`. Zero affected rows means another worker won and the claimant must retry or return no work.

The worker extends the lease while the prompt is running. A server crash can therefore recover abandoned work without allowing a live worker and a recovery worker to execute the same prompt concurrently.

### Completion

Completion and failure updates must include prompt ID and worker ID in their `WHERE` clause. A worker whose lease was taken over must not mark the replacement run completed or failed.

## 3. Make `SessionChat` enqueue instead of starting a runner

File: `pkg/agent/runtime/handlers/common/chat.go`

The current function directly creates a runner and starts a goroutine:

```diff
-    R, err := runner.New(runner.Config{
-        AppName:        ar.GetAppName(),
-        Agent:          a,
-        SessionService: s.Service,
-    })
-    if err != nil {
-        return nil, fmt.Errorf("while initializing runner for %q: %w", a.Name(), err)
-    }
-
-    evtChan := make(chan *session.Event, 32)
-    errChan := make(chan error, 4)
-    chatCtx, chatStop := context.WithCancel(r.Ctx)
-
-    s.EventChan = evtChan
-    s.ErrorChan = errChan
-    s.StopFunc = chatStop
-    ar.SetSession(s)
-
-    go func() {
-        streamingMode := agent.StreamingModeNone
-        for event, err := range R.Run(chatCtx, p.User, p.Sid, userMsg, agent.RunConfig{
-            StreamingMode: streamingMode,
-        }, runner.WithYieldUserMessage()) {
-            if err == nil {
-                evtChan <- event
-            } else {
-                errChan <- err
-            }
-        }
-    }()
-
-    return s, nil
+    prompt, err := ar.GetPromptQueue().EnqueuePrompt(r.Ctx, EnqueuePromptRequest{
+        AppName:   ar.GetAppName(),
+        UserID:    p.User,
+        SessionID: p.Sid,
+        Payload:   p,
+    })
+    if err != nil {
+        return nil, fmt.Errorf("enqueue chat prompt: %w", err)
+    }
+
+    ar.GetPromptDispatcher().Notify(p.Sid)
+    return &ChatEnqueueResult{Session: s, Prompt: prompt}, nil
 }
```

The exact return type change must be propagated to websocket and TUI callers. Returning the durable prompt ID/status is necessary so clients can display submission and completion accurately.

All runner construction and execution moves into the server dispatcher. `SessionChat` does not create a runner, event channel, cancellation context, or goroutine after this refactor.

## 4. Add a server-owned dispatcher

New file: `pkg/agent/runtime/prompt_dispatcher.go`

```go
type PromptDispatcher struct {
    runtime *Runtime

    mu      sync.Mutex
    workers map[string]context.CancelFunc
}

func (d *PromptDispatcher) Notify(sessionID string) {
    d.mu.Lock()
    defer d.mu.Unlock()

    if _, running := d.workers[sessionID]; running {
        return
    }

    ctx, cancel := context.WithCancel(d.runtime.Ctx)
    d.workers[sessionID] = cancel
    go d.runSession(ctx, sessionID)
}
```

There is one worker goroutine per active session, not one global worker:

```go
func (d *PromptDispatcher) runSession(ctx context.Context, sessionID string) {
    defer d.removeWorker(sessionID)

    for {
        prompt, err := d.claimNext(ctx, sessionID)
        if err != nil || prompt == nil {
            return
        }

        d.executePrompt(ctx, prompt)
        // executePrompt does not return until ADK has stopped and any
        // interrupted function responses have been persisted.
    }
}
```

Concurrency model:

- Worker A executes Session A's next prompt.
- Worker B executes Session B's next prompt at the same time.
- Worker A never executes two Session A prompts concurrently.
- Viewing or leaving a TUI session has no effect on either worker.

The in-memory worker map is only a notification optimization. Database status, claiming, and leases are authoritative. A missed in-process notification must be handled by a periodic database poll and startup recovery.

## 5. Move agent execution into the dispatcher

The current runner body from `common.SessionChat` moves into `executePrompt` with these changes:

```diff
+func (d *PromptDispatcher) executePrompt(parent context.Context, prompt *Prompt) {
+    runCtx, cancel := context.WithCancel(parent)
+    d.registerCancellation(prompt.ID, cancel)
+    defer d.unregisterCancellation(prompt.ID)
+
+    events, errs := d.openPromptStreams(prompt.SessionID, prompt.ID)
+    defer close(events)
+
+    invocationIDs := make(map[string]struct{})
+    runErr := error(nil)
+
+    for event, err := range d.runADK(runCtx, prompt) {
+        if err != nil {
+            runErr = errors.Join(runErr, err)
+            errs <- err
+            continue
+        }
+        if event != nil {
+            invocationIDs[event.InvocationID] = struct{}{}
+        }
+        events <- event
+    }
+
+    if runCtx.Err() != nil {
+        repairCtx := context.WithoutCancel(runCtx)
+        if err := finalizeInterruptedCalls(
+            repairCtx, d.runtime.S, d.runtime.AppName, prompt, invocationIDs,
+        ); err != nil {
+            runErr = errors.Join(runErr, err)
+        }
+    }
+
+    d.finishPrompt(prompt, runErr)
+}
```

The final implementation must handle blocked event sends during cancellation so a disconnected client cannot prevent interruption cleanup. Event delivery should have a subscriber-owned buffer/drain policy rather than allowing backpressure to strand the worker forever.

## 6. Finalize interrupted function calls before dequeuing again

New file: `pkg/agent/runtime/handlers/common/chat_interrupt.go`, or a runtime-local equivalent if common no longer owns execution.

For each interrupted invocation:

1. Reload the session after the ADK iterator terminates.
2. Collect function-call IDs and function-response IDs for that invocation.
3. Exclude calls listed in `LongRunningToolIDs`.
4. Group unanswered calls by author, branch, and isolation scope.
5. Append terminal responses with the original call IDs using a non-cancelled context.
6. Mark the queue record terminal only after this write commits.
7. Only then let the session worker claim its next prompt.

Response part:

```go
&genai.Part{
    FunctionResponse: &genai.FunctionResponse{
        ID:   call.ID,
        Name: call.Name,
        Response: map[string]any{
            "status": "interrupted",
            "error":  "Tool execution was interrupted by the user",
        },
    },
}
```

Response event fields:

```go
&session.Event{
    ID:             uuid.NewString(),
    InvocationID:   invocationID,
    Author:         callEvent.Author,
    Branch:         callEvent.Branch,
    IsolationScope: callEvent.IsolationScope,
    Timestamp:      time.Now().UTC(),
    Content: &genai.Content{
        Role:  genai.RoleUser,
        Parts: responseParts,
    },
    LLMResponse: model.LLMResponse{
        Interrupted:  true,
        TurnComplete: true,
    },
}
```

The original function-call event is not deleted or mutated. Existing response IDs make finalization idempotent. This removes the incomplete history that causes ADK to log the warning on every later request.

## 7. Interrupt through the server, preserving durable queued prompts

File: `pkg/agent/cmd/tui/chat.go`

```diff
         case key.Matches(msg, m.keymap.interrupt):
-            if m.root.asession != nil && m.root.asession.StopFunc != nil {
-                m.root.asession.StopFunc()
-                m.root.msg = "agent interrupt requested"
-                m.activity = ""
-                m.textarea.Focus()
-            }
-            return m, nil
+            return m, m.root.interruptActivePrompt(m.root.currSid)
```

The interrupt operation calls the server/runtime dispatcher:

```go
func (d *PromptDispatcher) Interrupt(sessionID string) error {
    // Cancel only the active prompt for this session. Do not delete or alter
    // queued database rows. The session worker performs finalization and then
    // claims the next queued prompt.
}
```

Cancellation is active-prompt state, not a session-wide shutdown and not a queue purge.

## 8. TUI becomes a queue client, not a queue owner

Files: `pkg/agent/cmd/tui/root.go`, `pkg/agent/cmd/tui/chat.go`

Remove any proposed TUI-local queue/running maps. They must not be added:

```diff
-    running      map[string]bool
-    promptQueues map[string][]string
```

`alt+enter` always submits to `SessionChat`; the server decides whether execution starts immediately or remains queued.

Queue display comes from server state:

```diff
+    queueCount int
+    activePromptID string
```

These fields are a read-only view cache keyed by session ID, not authoritative scheduling state. They are updated from enqueue responses, queue list responses, and server events such as:

```text
session.prompt.queued
session.prompt.started
session.prompt.completed
session.prompt.failed
session.prompt.interrupted
```

Switching sessions changes only which cached session state is displayed. Background workers and streams continue independently.

## 9. Startup and crash recovery

During runtime initialization:

```diff
 func NewRuntime(hr *vegruntime.Runtime) (*Runtime, error) {
@@
     if err := R.init(); err != nil {
         return R, err
     }
+
+    if err := R.promptDispatcher.Recover(ctx); err != nil {
+        return R, fmt.Errorf("recover prompt queue: %w", err)
+    }
 
     return R, nil
 }
```

Recovery requirements:

- Requeue `running` rows whose lease is expired.
- Do not requeue work owned by a live lease.
- Mark interrupted invocations for function-response finalization before re-execution.
- Resume polling queued rows for all sessions.
- Ensure prompt execution is idempotent enough for crash recovery, or record execution/finalization stages so recovery does not duplicate tool side effects blindly.

At minimum, a prompt whose ADK user event was already persisted must not be appended again as a new user message during recovery. The implementation must choose and test an explicit crash policy: resume safely where possible, otherwise finalize it as failed/interrupted and continue with later queued prompts.

## 10. Regression tests

Database queue tests:

- enqueue persists prompts and settings;
- per-session FIFO order is stable;
- only one claimant wins a row under concurrent claims;
- Session A and Session B can be claimed concurrently;
- completion with a stale worker ID cannot overwrite a replacement worker;
- expired leases recover, live leases do not.

Dispatcher tests:

- two prompts for one session never overlap;
- agents for different sessions do overlap;
- switching the visible TUI session does not affect either worker;
- a queued prompt survives a simulated TUI disconnect;
- interrupting A does not interrupt B and does not delete A's queued prompts;
- the next prompt starts only after interrupted-response finalization.

Interruption tests:

- unanswered calls receive matching interrupted responses;
- finalization is idempotent;
- existing responses and long-running calls are untouched;
- the next model request contains matching call/response IDs and ADK does not drop the call.

## Validation

```sh
gofmt -w <changed-go-files>
go test ./pkg/agent/services/session ./pkg/agent/runtime/... ./pkg/agent/cmd/tui
go install ./cmd/veg
veg version
```

No implementation changes have been applied.

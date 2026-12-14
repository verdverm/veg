package limits

import (
	"context"
	"fmt"
	"iter"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/models"
)

type testEvents []*session.Event

func (e testEvents) All() iter.Seq[*session.Event] {
	return func(yield func(*session.Event) bool) {
		for _, event := range e {
			if !yield(event) {
				return
			}
		}
	}
}
func (e testEvents) Len() int                { return len(e) }
func (e testEvents) At(i int) *session.Event { return e[i] }

type testSession struct{ events testEvents }

func (s *testSession) ID() string                { return "session" }
func (s *testSession) AppName() string           { return "app" }
func (s *testSession) UserID() string            { return "user" }
func (s *testSession) State() session.State      { return nil }
func (s *testSession) Events() session.Events    { return s.events }
func (s *testSession) LastUpdateTime() time.Time { return time.Time{} }

type testAgentContext struct {
	agent.ContextMock
	id      string
	session *testSession
}

func (c *testAgentContext) InvocationID() string { return c.id }

// ContextMock panics on the context.Context methods; tokenizer calls go through
// net/http under the HTTP provider, so satisfy them here.
func (c *testAgentContext) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *testAgentContext) Done() <-chan struct{}       { return nil }
func (c *testAgentContext) Err() error                  { return nil }
func (c *testAgentContext) Session() session.Session {
	if c.session == nil {
		return nil
	}
	return c.session
}

func testContext(id string) *testAgentContext { return &testAgentContext{id: id} }

func testPolicy(t *testing.T, cfg config.Limits) *Policy {
	t.Helper()
	tokens, err := models.NewLocalTokenizer("", "o200k_base")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Compile(config.ResolveLimits(config.Limits{}, &cfg), config.Guidance{}, tokens, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBatchHierarchyAndUnlimited(t *testing.T) {
	one, two, unlimited := 1, 2, -1
	p := testPolicy(t, config.Limits{
		Session: config.SessionLimitConfig{Event: config.UnitLimits{MaxBatchSize: &two}},
		Tools:   config.ToolLimitConfig{Limits: config.UnitLimits{MaxBatchSize: &one}},
	})
	if err := p.CheckBatch("fs_read", 2); err == nil {
		t.Fatal("most specific batch limit should apply")
	}
	p = testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxBatchSize: &unlimited}}})
	if err := p.CheckBatch("fs_read", 10000); err != nil {
		t.Fatalf("-1 must disable limit: %v", err)
	}
}

func TestToolSelectorPrecedence(t *testing.T) {
	max, group, exact := 100, 5, 2
	p := testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{
		Limits: config.UnitLimits{MaxBatchSize: &max},
		Rules: map[string]config.ToolLimitRule{
			"*":       {Limits: config.UnitLimits{MaxBatchSize: &group}},
			"fs_read": {Limits: config.UnitLimits{MaxBatchSize: &exact}},
		},
	}})
	if got := p.BatchSize("fs_read", 10); got != 2 {
		t.Fatalf("exact selector limit = %d, want 2", got)
	}
}

func TestOutputPrefixAndMetadata(t *testing.T) {
	max := 2
	p := testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: &max}}})
	got := p.LimitItemOutput(testContext("output"), "exec", "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen")
	if got.Notice == "" || got.Content == "" || got.Original <= got.Kept {
		t.Fatalf("truncation result = %+v", got)
	}
	want := fmt.Sprintf("kept %d of %d tokens", got.Kept, got.Original)
	if !strings.Contains(got.Notice, want) {
		t.Fatalf("notice = %q, want %q", got.Notice, want)
	}
}

func TestPerToolGuidance(t *testing.T) {
	max := 2
	p, err := Compile(config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: &max}}}, config.Guidance{Tools: config.ToolGuidanceConfig{
		Guidance: config.UnitGuidance{MaxOutputTokens: "generic"},
		Rules:    map[string]config.ToolGuidanceRule{"exec": {Guidance: config.UnitGuidance{MaxOutputTokens: "exec-specific"}}},
	}}, Tokenizer(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := p.LimitItemOutput(testContext("guidance"), "exec", "one two three four five six seven eight")
	if !strings.Contains(got.Notice, "exec-specific") || strings.Contains(got.Notice, "generic") {
		t.Fatalf("notice = %q", got.Notice)
	}
}

func TestToolCallBudgetBeforeSideEffects(t *testing.T) {
	max := 1
	p := testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxToolCalls: &max}}})
	ctx := testContext("calls")
	if got := p.GuardToolCall(ctx, "exec"); got != nil {
		t.Fatalf("first call rejected: %v", got)
	}
	if got := p.GuardToolCall(ctx, "exec"); got == nil {
		t.Fatal("second call should be rejected before execution")
	}
}

func callPart(id string) *genai.Part {
	return &genai.Part{FunctionCall: &genai.FunctionCall{ID: id, Name: "fs_read"}}
}

func TestEventToolCalls(t *testing.T) {
	max := 2
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Event: config.UnitLimits{MaxToolCalls: &max}}})
	ctx := testContext("event")
	resp := &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
		{Text: "thinking"}, callPart("1"), callPart("2"), callPart("3"), callPart("4"),
	}}}
	limited := p.GuardModelResponse(ctx, resp)
	if limited == nil {
		t.Fatal("want replacement")
	}
	calls := 0
	for _, part := range limited.Content.Parts {
		if part.FunctionCall != nil {
			calls++
		}
	}
	if calls != 2 || len(resp.Content.Parts) != 5 {
		t.Fatalf("calls = %d, original parts = %d", calls, len(resp.Content.Parts))
	}
	if p.GuardModelResponse(ctx, &model.LLMResponse{Partial: true}) != nil {
		t.Fatal("partial responses pass through")
	}
}

func TestOversizedFunctionCallIsDropped(t *testing.T) {
	max := 2
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Event: config.UnitLimits{MaxOutputTokens: &max}}})
	resp := &model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{{
		FunctionCall: &genai.FunctionCall{Name: "fs_write", Args: map[string]any{"content": "a very large value that must never be truncated and executed"}},
	}}}}
	limited := p.GuardModelResponse(testContext("oversized-call"), resp)
	for _, part := range limited.Content.Parts {
		if part.FunctionCall != nil {
			t.Fatalf("over-limit call survived: %#v", part.FunctionCall)
		}
	}
}

func TestSessionLimitsWithoutOutputTokenLimit(t *testing.T) {
	max := 1
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Limits: config.SessionLimits{MaxTurns: &max}}})
	ctx := testContext("next")
	ctx.session = &testSession{events: testEvents{
		{
			InvocationID: "previous1", Author: "user",
			LLMResponse: model.LLMResponse{Content: genai.NewContentFromText("hello", genai.RoleUser)},
		},
		{
			InvocationID: "previous2", Author: "user",
			LLMResponse: model.LLMResponse{Content: genai.NewContentFromText("again", genai.RoleUser)},
		},
	}}
	if err := p.CheckSession(ctx); err == nil {
		t.Fatal("maxTurns was not enforced without maxOutputTokens")
	}
}

func TestCheckSessionCountsCurrentUserEventOnce(t *testing.T) {
	max := 1
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Limits: config.SessionLimits{MaxTurns: &max}}})
	// The runner appends the user message before BeforeAgent runs, so the
	// session already holds the turn being started and must not be counted
	// again on top of the stored events.
	ctx := testContext("first")
	ctx.session = &testSession{events: testEvents{{
		InvocationID: "first", Author: "user",
		LLMResponse: model.LLMResponse{Content: genai.NewContentFromText("hello", genai.RoleUser)},
	}}}
	if err := p.CheckSession(ctx); err != nil {
		t.Fatalf("first prompt of a new session was rejected: %v", err)
	}

	second := testContext("second")
	second.session = &testSession{events: testEvents{
		{
			InvocationID: "first", Author: "user",
			LLMResponse: model.LLMResponse{Content: genai.NewContentFromText("hello", genai.RoleUser)},
		},
		{
			InvocationID: "second", Author: "user",
			LLMResponse: model.LLMResponse{Content: genai.NewContentFromText("again", genai.RoleUser)},
		},
	}}
	if err := p.CheckSession(second); err == nil {
		t.Fatal("maxTurns was not enforced on the second prompt")
	}
}

func TestSessionUsageUsesModelTokenMetadata(t *testing.T) {
	max := 10
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Limits: config.SessionLimits{MaxOutputTokens: &max}}})
	ctx := testContext("tokens")
	ctx.session = &testSession{events: testEvents{{
		InvocationID: "tokens",
		LLMResponse:  model.LLMResponse{UsageMetadata: &genai.GenerateContentResponseUsageMetadata{CandidatesTokenCount: 8, ThoughtsTokenCount: 3}},
	}}}
	if got := p.sessionUsage(ctx).session.outputTokens; got != 11 {
		t.Fatalf("output tokens = %d, want exact metadata total 11", got)
	}
	resp := &model.LLMResponse{Content: genai.NewContentFromText("next", genai.RoleModel), UsageMetadata: &genai.GenerateContentResponseUsageMetadata{CandidatesTokenCount: 1}}
	if limited := p.GuardModelResponse(ctx, resp); limited == nil || !limited.TurnComplete {
		t.Fatal("provider-reported output token budget was not enforced")
	}
}

func TestTurnToolCallsIncludeCurrentEvent(t *testing.T) {
	max := 1
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Turn: config.TurnLimits{UnitLimits: config.UnitLimits{MaxToolCalls: &max}}}})
	ctx := testContext("turn-calls")
	ctx.session = &testSession{events: testEvents{{
		InvocationID: "turn-calls",
		LLMResponse:  model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{{FunctionResponse: &genai.FunctionResponse{}}}}},
	}}}
	resp := &model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{callPart("2")}}}
	limited := p.GuardModelResponse(ctx, resp)
	for _, part := range limited.Content.Parts {
		if part.FunctionCall != nil {
			t.Fatal("second call in turn was not dropped")
		}
	}
}

func TestAggregateTurnOutputLimit(t *testing.T) {
	max := 12
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Turn: config.TurnLimits{UnitLimits: config.UnitLimits{MaxOutputTokens: &max}}}})
	ctx := testContext("aggregate-output")
	if got := p.GuardToolResult(ctx, "exec", map[string]any{"content": "one two three four"}); got != nil {
		t.Fatalf("first result unexpectedly limited: %#v", got)
	}
	got := p.GuardToolResult(ctx, "exec", map[string]any{"content": "five six seven eight nine ten eleven twelve"})
	if got == nil || got["truncated"] != true || got["note"] == "" {
		t.Fatalf("aggregate result was not limited: %#v", got)
	}
}

func TestNilTokenizerBypassesOutputLimits(t *testing.T) {
	zero := 0
	p, err := Compile(config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: &zero}}}, config.Guidance{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := p.LimitItemOutput(testContext("nil-tokenizer"), "exec", "unmodified")
	if got.Content != "unmodified" || got.Notice != "" {
		t.Fatalf("nil-tokenizer result = %+v", got)
	}
	// GuardToolResult used to count through the tokenizer directly and nil-panic.
	if got := p.GuardToolResult(testContext("nil-tokenizer"), "exec", map[string]any{"content": "hello"}); got != nil {
		t.Fatalf("nil-tokenizer GuardToolResult = %#v", got)
	}
}

func TestEventToolResultGuidance(t *testing.T) {
	max := 1
	p, err := Compile(config.Limits{Session: config.SessionLimitConfig{Event: config.UnitLimits{MaxOutputTokens: &max}}}, config.Guidance{
		Session: config.SessionGuidanceConfig{Event: config.UnitGuidance{MaxOutputTokens: "event-specific"}},
		Tools:   config.ToolGuidanceConfig{Guidance: config.UnitGuidance{MaxOutputTokens: "tool-specific"}},
	}, Tokenizer(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := p.GuardToolResult(testContext("event-guidance"), "exec", map[string]any{"content": "one two three four"})
	note, _ := got["note"].(string)
	if !strings.Contains(note, "event-specific") || strings.Contains(note, "tool-specific") {
		t.Fatalf("event guidance = %q", note)
	}
}

func TestZeroOutputTokensRetainsNothing(t *testing.T) {
	zero := 0
	p := testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: &zero}}})
	got := p.LimitItemOutput(testContext("zero"), "exec", "some output")
	if got.Content != "" || got.Kept != 0 || got.Notice == "" {
		t.Fatalf("zero-limit result = %+v", got)
	}
}

func TestLimitResponseCompletesTurn(t *testing.T) {
	if got := limitResponse("stop"); !got.TurnComplete {
		t.Fatal("limit response must complete the ADK turn without relying on unsupported EndInvocation callbacks")
	}
}

func TestStepCountsIgnoreUserPartsAndPairToolEvents(t *testing.T) {
	p := testPolicy(t, config.Limits{})
	ctx := testContext("steps")
	ctx.session = &testSession{events: testEvents{
		{InvocationID: "steps", Author: "user", LLMResponse: model.LLMResponse{Content: &genai.Content{Role: genai.RoleUser, Parts: []*genai.Part{{Text: "one"}, {Text: "two"}}}}},
		{InvocationID: "steps", LLMResponse: model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{callPart("1")}}}},
		{InvocationID: "steps", LLMResponse: model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{{FunctionResponse: &genai.FunctionResponse{}}}}}},
	}}
	if got := p.sessionUsage(ctx).session.steps; got != 1 {
		t.Fatalf("steps = %d, want one call/response pair", got)
	}
}

func TestTruncatedResultChargesKeptTokens(t *testing.T) {
	turn, event := 40, 8
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{
		Turn:  config.TurnLimits{UnitLimits: config.UnitLimits{MaxOutputTokens: &turn}},
		Event: config.UnitLimits{MaxOutputTokens: &event},
	}})
	ctx := testContext("charge-kept")
	first := p.GuardToolResult(ctx, "exec", map[string]any{"content": strings.Repeat("word ", 60)})
	if first == nil || first["truncated"] != true {
		t.Fatalf("first result was not limited: %#v", first)
	}
	// The turn budget charges the tokens retained, not the tokens produced, so
	// a second, small result still goes through.
	if got := p.GuardToolResult(ctx, "exec", map[string]any{"content": "short result"}); got != nil {
		t.Fatalf("second result after a truncated one was emptied: %#v", got)
	}
}

func TestGuardToolResultScansSessionOutsidePolicyLock(t *testing.T) {
	turn := 1000
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{
		Turn: config.TurnLimits{UnitLimits: config.UnitLimits{MaxOutputTokens: &turn}},
	}})
	probe := &lockedSession{policy: p}
	ctx := &lockProbeContext{testAgentContext: testContext("lock-scope"), s: probe}
	if got := p.GuardToolResult(ctx, "exec", map[string]any{"content": "hello"}); got != nil {
		t.Fatalf("unexpected limit: %#v", got)
	}
	if probe.lockHeld {
		t.Fatal("sessionUsage ran while the policy mutex was held")
	}
}

// lockedSession reports whether the policy mutex was held while the event scan
// ran. TryLock from the owning goroutine fails only when the lock is held.
type lockedSession struct {
	testSession
	policy   *Policy
	lockHeld bool
}

func (s *lockedSession) Events() session.Events {
	if !s.policy.mu.TryLock() {
		s.lockHeld = true
	} else {
		s.policy.mu.Unlock()
	}
	return s.testSession.Events()
}

type lockProbeContext struct {
	*testAgentContext
	s *lockedSession
}

func (c *lockProbeContext) Session() session.Session { return c.s }

// wrappedCallbackContext and wrappedToolContext produce the contexts ADK
// actually hands to callbacks and tools. Both hide the session: their Session()
// returns nil, so a policy that only asks the context sees no history.
func wrappedCallbackContext(inv agent.InvocationContext) agent.Context {
	return agent.NewCallbackContextWithArtifactTracking(inv, nil)
}

func wrappedToolContext(inv agent.InvocationContext) agent.Context {
	return agent.NewToolContext(inv, "call-1", nil, nil)
}

func TestCheckSessionSeesHistoryThroughCallbackWrapper(t *testing.T) {
	max := 1
	tokens, err := models.NewLocalTokenizer("", "o200k_base")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.ResolveLimits(config.Limits{}, &config.Limits{Session: config.SessionLimitConfig{Limits: config.SessionLimits{MaxTurns: &max}}})
	// The fetcher is the only way the wrapper can see the session.
	p, err := Compile(cfg, config.Guidance{}, tokens, func(agent.Context) session.Session {
		return &testSession{events: testEvents{
			{InvocationID: "previous1", Author: "user", LLMResponse: model.LLMResponse{Content: genai.NewContentFromText("hello", genai.RoleUser)}},
			{InvocationID: "previous2", Author: "user", LLMResponse: model.LLMResponse{Content: genai.NewContentFromText("again", genai.RoleUser)}},
		}}
	})
	if err != nil {
		t.Fatal(err)
	}
	inv := &testAgentContext{id: "next", session: &testSession{}}
	wrapped := wrappedCallbackContext(inv)
	if wrapped.Session() != nil {
		t.Fatal("callback context unexpectedly exposes Session()")
	}
	if err := p.CheckSession(wrapped); err == nil {
		t.Fatal("maxTurns was not enforced through a callback context")
	}
	if err := p.CheckSession(wrappedToolContext(inv)); err == nil {
		t.Fatal("maxTurns was not enforced through a tool context")
	}
}

func TestGuardModelResponseSeesHistoryThroughToolWrapper(t *testing.T) {
	max := 10
	tokens, err := models.NewLocalTokenizer("", "o200k_base")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.ResolveLimits(config.Limits{}, &config.Limits{Session: config.SessionLimitConfig{Limits: config.SessionLimits{MaxOutputTokens: &max}}})
	p, err := Compile(cfg, config.Guidance{}, tokens, func(agent.Context) session.Session {
		return &testSession{events: testEvents{{
			InvocationID: "inv",
			LLMResponse:  model.LLMResponse{UsageMetadata: &genai.GenerateContentResponseUsageMetadata{CandidatesTokenCount: 8, ThoughtsTokenCount: 3}},
		}}}
	})
	if err != nil {
		t.Fatal(err)
	}
	inv := &testAgentContext{id: "inv", session: &testSession{}}
	wrapped := wrappedToolContext(inv)
	if wrapped.Session() != nil {
		t.Fatal("tool context unexpectedly exposes Session()")
	}
	resp := &model.LLMResponse{Content: genai.NewContentFromText("next", genai.RoleModel)}
	if limited := p.GuardModelResponse(wrapped, resp); limited == nil || !limited.TurnComplete {
		t.Fatal("session output budget was not enforced through a tool context")
	}
}

// A failing lookup must degrade to "no session" rather than fail the tool call.
func TestSessionFetcherFailureDegrades(t *testing.T) {
	turn := 100
	tokens, err := models.NewLocalTokenizer("", "o200k_base")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.ResolveLimits(config.Limits{}, &config.Limits{Session: config.SessionLimitConfig{Turn: config.TurnLimits{UnitLimits: config.UnitLimits{MaxOutputTokens: &turn}}}})
	p, err := Compile(cfg, config.Guidance{}, tokens, func(agent.Context) session.Session { return nil })
	if err != nil {
		t.Fatal(err)
	}
	inv := &testAgentContext{id: "inv", session: &testSession{events: testEvents{{
		InvocationID: "inv",
		LLMResponse:  model.LLMResponse{UsageMetadata: &genai.GenerateContentResponseUsageMetadata{CandidatesTokenCount: 500}},
	}}}}
	if got := p.GuardToolResult(wrappedToolContext(inv), "exec", map[string]any{"content": "hello"}); got != nil {
		t.Fatalf("lookup failure should degrade to no history, got %#v", got)
	}
}

func TestSessionServiceFetcherUsesServiceAndDegradesOnError(t *testing.T) {
	ctx := context.Background()
	svc := session.InMemoryService()
	created, err := svc.Create(ctx, &session.CreateRequest{AppName: "app", UserID: "user", SessionID: "session"})
	if err != nil {
		t.Fatal(err)
	}
	for _, inv := range []string{"previous1", "previous2"} {
		event := session.NewEvent(ctx, inv)
		event.Author = "user"
		event.Content = genai.NewContentFromText("hello", genai.RoleUser)
		if err := svc.AppendEvent(ctx, created.Session, event); err != nil {
			t.Fatal(err)
		}
	}
	max := 1
	tokens, err := models.NewLocalTokenizer("", "o200k_base")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.ResolveLimits(config.Limits{}, &config.Limits{Session: config.SessionLimitConfig{Limits: config.SessionLimits{MaxTurns: &max}}})
	p, err := Compile(cfg, config.Guidance{}, tokens, SessionServiceFetcher(svc))
	if err != nil {
		t.Fatal(err)
	}
	// The context's own Session() is empty, so this proves the service path;
	// the callback wrapper hides it as well.
	inv := &testAgentContext{id: "next", session: &testSession{}}
	if err := p.CheckSession(wrappedCallbackContext(inv)); err == nil {
		t.Fatal("session service history was not consulted")
	}

	// An unknown session is a lookup error, not a failure of the limit check.
	missing := SessionServiceFetcher(svc)(&missingSessionAgentContext{testAgentContext: testContext("next")})
	if missing != nil {
		t.Fatalf("missing session returned %#v", missing)
	}
}

type missingSessionAgentContext struct{ *testAgentContext }

func (c *missingSessionAgentContext) AppName() string   { return "app" }
func (c *missingSessionAgentContext) UserID() string    { return "user" }
func (c *missingSessionAgentContext) SessionID() string { return "missing" }

func TestHTTPTokenizerCountsToolResults(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"count": 5}`)
	}))
	defer server.Close()
	httpTokens := models.NewHTTPTokenizer("qwen", server.URL+"/v1", models.HeaderConfig{})
	local, err := models.NewLocalTokenizer("", "o200k_base")
	if err != nil {
		t.Fatal(err)
	}
	// A result that fits the budget is counted, not truncated, so the provider
	// count is what drives the accounting when provider is "http".
	turn := 1000
	cfg := config.Limits{Session: config.SessionLimitConfig{
		Turn: config.TurnLimits{UnitLimits: config.UnitLimits{MaxOutputTokens: &turn}},
	}}
	remote, err := Compile(cfg, config.Guidance{}, httpTokens, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := remote.GuardToolResult(testContext("http"), "exec", map[string]any{"content": "one two three four five six"}); got != nil {
		t.Fatalf("first result unexpectedly limited: %#v", got)
	}
	localPolicy, err := Compile(cfg, config.Guidance{}, local, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := localPolicy.GuardToolResult(testContext("http"), "exec", map[string]any{"content": "one two three four five six"}); got != nil {
		t.Fatalf("first result unexpectedly limited: %#v", got)
	}
	if remote.toolOutputTokens != 5 {
		t.Fatalf("http provider charge = %d, want provider count 5", remote.toolOutputTokens)
	}
	if localPolicy.toolOutputTokens == remote.toolOutputTokens {
		t.Fatal("http provider charge matches the local codec; CountTokens is not used")
	}
}

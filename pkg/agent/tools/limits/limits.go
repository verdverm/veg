// Package limits guards how much tool output a model can pull into the
// session context. Limits are configurable per deployment and per agent via
// config.ToolLimits; this package holds the resolved values plus per-invocation
// turn counters.
package limits

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
)

// defaultGuidance is appended to every limit-exceeded notice unless
// config.ToolLimits.Guidance overrides it.
const defaultGuidance = "This tool result was withheld before reaching the context. Reply with a more targeted request: narrow glob/grep patterns, name specific paths, batch at most maxBatchRequests items, and read line ranges (startLine/endLine) instead of whole files."

// limitMessages holds the detail format string for each limit-exceeded kind.
var limitMessages = map[string]string{
	"maxBatchRequests":   "%s received %d requests, max is %d",
	"maxOutputBytes":     "%s output of %d bytes exceeds the %d byte limit",
	"maxTurnOutputBytes": "tool output of %d bytes exceeds the %d byte per-turn budget",
	"maxReadsPerTurn":    "%s is read %d of this turn's %d whole-file reads; further whole-file reads are blocked",
	"maxToolCalls":       "%d tool calls requested, max is %d; the last %d were dropped and did not run",
}

var (
	mu     sync.Mutex
	limits = config.DefaultToolLimits()
)

// Configure layers deployment and agent limits over the built-in defaults.
// Safe to call on every agent build; values are merged, never accumulated.
func Configure(l config.ToolLimits) {
	mu.Lock()
	defer mu.Unlock()
	limits = config.MergeToolLimits(config.DefaultToolLimits(), l)
}

// Get returns the resolved limits.
func Get() config.ToolLimits {
	mu.Lock()
	defer mu.Unlock()
	return limits
}

// allowed reports whether n fits within max. A zero max means unset (no
// limit); a negative max explicitly disables the check.
func allowed(n, max int) bool {
	return max <= 0 || n <= max
}

// notice formats a limit-exceeded message from a limit kind and the kind's
// detail format arguments. The model never sees withheld content, only this text.
func notice(kind string, args ...any) string {
	g := Get().Guidance
	if strings.TrimSpace(g) == "" {
		g = defaultGuidance
	}
	return fmt.Sprintf("limit exceeded (%s): %s. %s", kind, fmt.Sprintf(limitMessages[kind], args...), g)
}

// CheckBatch bounds the size of a batch tool's requests array.
func CheckBatch(toolName string, n int) error {
	max := Get().MaxBatchRequests
	if !allowed(n, max) {
		return fmt.Errorf("%s", notice("maxBatchRequests", toolName, n, max))
	}
	return nil
}

// CheckItemOutput bounds a single request's output for a tool.
func CheckItemOutput(toolName, output string) error {
	max := outputLimit(toolName)
	if !allowed(len(output), max) {
		return fmt.Errorf("%s", notice("maxOutputBytes", toolName, len(output), max))
	}
	return nil
}

func outputLimit(toolName string) int {
	l := Get()
	if v, ok := l.OutputLimits[toolName]; ok {
		return v
	}
	return l.MaxOutputBytes
}

//
// per-invocation turn counters
//

type turnState struct {
	lastAt      time.Time
	outputBytes int
	fullReads   int
}

var (
	turnMu sync.Mutex
	turns  = map[string]*turnState{}
)

// maxTrackedTurns bounds the registry; invocations are unique ids, so without
// pruning the map would only ever grow.
const maxTrackedTurns = 128

func turnFor(invocationID string) *turnState {
	turnMu.Lock()
	defer turnMu.Unlock()
	t, ok := turns[invocationID]
	if !ok {
		if len(turns) >= maxTrackedTurns {
			pruneTurnsLocked()
		}
		t = &turnState{lastAt: time.Now()}
		turns[invocationID] = t
	}
	t.lastAt = time.Now()
	return t
}

func pruneTurnsLocked() {
	ids := make([]string, 0, len(turns))
	for id := range turns {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		return turns[ids[i]].lastAt.Before(turns[ids[j]].lastAt)
	})
	for _, id := range ids[:len(ids)/2] {
		delete(turns, id)
	}
}

// NoteFullRead counts a whole-file read for the invocation. Reading a file
// without a line range is the pattern that turns a glob into a context blowout,
// so once MaxReadsPerTurn is reached, further whole-file reads are withheld.
func NoteFullRead(invocationID, toolName string) error {
	l := Get()
	t := turnFor(invocationID)
	t.fullReads++
	if !allowed(t.fullReads, l.MaxReadsPerTurn) {
		return fmt.Errorf("%s", notice("maxReadsPerTurn", toolName, t.fullReads, l.MaxReadsPerTurn))
	}
	return nil
}

// RecordOutput adds size to the invocation's output total and reports whether
// the turn budget has been spent. Once spent, further tool output is withheld
// so the excess never reaches the context.
func RecordOutput(invocationID string, size int) error {
	l := Get()
	t := turnFor(invocationID)
	t.outputBytes += size
	if !allowed(t.outputBytes, l.MaxTurnOutputBytes) {
		return fmt.Errorf("%s", notice("maxTurnOutputBytes", t.outputBytes, l.MaxTurnOutputBytes))
	}
	return nil
}

// withheld is the response shape returned to the model when output is dropped.
func withheld(errText string) map[string]any {
	return map[string]any{
		"status": "error",
		"error":  errText,
	}
}

//
// ADK callback adapters
//

// GuardBatchArgs rejects oversized requests arrays for any tool that takes a
// requests argument, before the tool runs.
func GuardBatchArgs(toolName string, args map[string]any) map[string]any {
	reqs, ok := args["requests"].([]any)
	if !ok {
		return nil
	}
	if err := CheckBatch(toolName, len(reqs)); err != nil {
		return withheld(err.Error())
	}
	return nil
}

// GuardToolResult tracks a tool result against the per-invocation output
// budget. It returns a replacement response when the result must be withheld,
// nil when it may pass through.
func GuardToolResult(invocationID string, result map[string]any) map[string]any {
	if result == nil {
		return nil
	}
	size, err := resultSize(result)
	if err != nil {
		return nil
	}
	if err := RecordOutput(invocationID, size); err != nil {
		return withheld(err.Error())
	}
	return nil
}

func resultSize(result map[string]any) (int, error) {
	encoded, err := json.Marshal(result)
	if err != nil {
		return 0, err
	}
	return len(encoded), nil
}

// LimitToolCalls bounds the number of tool calls in one model message. The
// excess calls are dropped from the replacement response, so they never run and
// never appear in the session history, and the model is told what was dropped.
// It returns nil when no replacement is needed.
func LimitToolCalls(resp *model.LLMResponse) *model.LLMResponse {
	l := Get()
	if resp == nil || resp.Partial || l.MaxToolCalls <= 0 {
		return nil
	}
	max := l.MaxToolCalls

	calls := 0
	for _, part := range contentParts(resp.Content) {
		if part.FunctionCall != nil {
			calls++
		}
	}
	if allowed(calls, max) {
		return nil
	}

	kept := make([]*genai.Part, 0, max)
	seen := 0
	dropped := 0
	for _, part := range contentParts(resp.Content) {
		if part.FunctionCall != nil {
			seen++
			if seen > max {
				dropped++
				continue
			}
		}
		kept = append(kept, part)
	}

	note := notice("maxToolCalls", calls, max, dropped)
	kept = append(kept, &genai.Part{Text: note})

	limited := *resp
	if resp.Content != nil {
		content := *resp.Content
		content.Parts = kept
		limited.Content = &content
	}
	return &limited
}

func contentParts(content *genai.Content) []*genai.Part {
	if content == nil {
		return nil
	}
	return content.Parts
}

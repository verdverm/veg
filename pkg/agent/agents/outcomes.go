package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/consts"
	"github.com/verdverm/veg/pkg/agent/policy"
)

// sessionUsage reads the account snapshot for a session handle, if any. The
// session service owns accounting; callbacks only read it.
func sessionUsage(sess *Session) policy.Usage {
	if sess == nil {
		return emptyUsage()
	}
	return sess.Usage()
}

func emptyUsage() policy.Usage {
	return policy.Usage{
		Session: policy.ScopeUsage{ToolCalls: map[string]int{}},
		Turn:    policy.ScopeUsage{ToolCalls: map[string]int{}},
	}
}

// verdictResult turns a refused verdict into the map shape ADK expects from a
// BeforeTool callback. Denials and limit refusals carry their own status
// values alongside the notice, so the model sees them as first-class
// non-success outcomes the same way it sees a tool error.
func verdictResult(v policy.Verdict) map[string]any {
	status := consts.StatusLimited
	if v.Scope == "permission" {
		status = consts.StatusDenied
	}
	result := map[string]any{"status": status, "error": v.Notice, "limit": v.Limit, "scope": v.Scope}
	if v.Scope == "permission" {
		result["permission"] = consts.StatusDenied
	}
	if v.Tool != "" {
		result["tool"] = v.Tool
	}
	if v.Resource != "" {
		result["resource"] = v.Resource
	}
	return result
}

// terminalResponse is the model-response shape that ends a turn with a notice.
func terminalResponse(text string) *model.LLMResponse {
	return &model.LLMResponse{Content: genai.NewContentFromText(text, genai.RoleModel), TurnComplete: true}
}

// trimResponseParts bounds every text part of a model response to the step
// output limit, so one oversized part cannot reach the session history or the
// next request whole. Each shortened part is followed by the limit notice. The
// response is copied, never mutated in place; nil means nothing was trimmed.
func trimResponseParts(ctx context.Context, pol *policy.Policy, resp *model.LLMResponse) *model.LLMResponse {
	if resp == nil || resp.Content == nil {
		return nil
	}
	parts := make([]*genai.Part, 0, len(resp.Content.Parts))
	trimmed := false
	for _, part := range resp.Content.Parts {
		if part == nil || part.Text == "" {
			parts = append(parts, part)
			continue
		}
		limited := pol.OutputTokens(ctx, "step", "model", part.Text)
		if limited.Kind != policy.Trim {
			parts = append(parts, part)
			continue
		}
		copied := *part
		copied.Text = limited.Text
		parts = append(parts, &copied, &genai.Part{Text: limited.Notice})
		trimmed = true
	}
	if !trimmed {
		return nil
	}
	out := *resp
	content := *resp.Content
	content.Parts = parts
	out.Content = &content
	return &out
}

// trimResponseCalls filters the tool calls past verdict.Keep out of the
// response handed to ADK so ADK neither executes them nor passes them to
// BeforeTool, and answers them itself with an artificial tool response event
// (role model, like every tool response). No call is dropped from history:
// the excess FunctionCall parts and their verdict FunctionResponse parts are
// persisted to the session paired by call ID. The input is never mutated.
func trimResponseCalls(ctx agent.Context, sess *Session, resp *model.LLMResponse, verdict policy.Verdict) (*model.LLMResponse, error) {
	if resp == nil || resp.Content == nil {
		return resp, nil
	}
	kept := make([]*genai.Part, 0, len(resp.Content.Parts))
	var excessCalls, responses []*genai.Part
	seen := 0
	for _, part := range resp.Content.Parts {
		if part != nil && part.FunctionCall != nil {
			seen++
			if seen > verdict.Keep {
				excessCalls = append(excessCalls, part)
				responses = append(responses, &genai.Part{FunctionResponse: &genai.FunctionResponse{
					ID:       part.FunctionCall.ID,
					Name:     part.FunctionCall.Name,
					Response: verdictResult(verdict),
				}})
				continue
			}
		}
		kept = append(kept, part)
	}
	if len(excessCalls) == 0 {
		return resp, nil
	}
	if sess != nil && sess.CanonicalSession != nil && sess.Service != nil {
		callEv := &session.Event{
			ID:           uuid.NewString(),
			InvocationID: ctx.InvocationID(),
			Author:       ctx.AgentName(),
			Branch:       ctx.Branch(),
			Timestamp:    time.Now().UTC(),
			Content:      &genai.Content{Role: genai.RoleModel, Parts: excessCalls},
		}
		respEv := &session.Event{
			ID:           uuid.NewString(),
			InvocationID: ctx.InvocationID(),
			Author:       ctx.AgentName(),
			Branch:       ctx.Branch(),
			Timestamp:    time.Now().UTC(),
			Content:      &genai.Content{Role: genai.RoleModel, Parts: responses},
		}
		if err := sess.Service.AppendEvent(ctx, sess.CanonicalSession, callEv); err != nil {
			return nil, err
		}
		if err := sess.Service.AppendEvent(ctx, sess.CanonicalSession, respEv); err != nil {
			return nil, err
		}
	}
	out := *resp
	content := *resp.Content
	content.Parts = kept
	out.Content = &content
	return &out, nil
}

// toolResultText returns the JSON encoding of a tool result, the text the
// model will see, so the size check measures what matters.
func toolResultText(result map[string]any) (string, bool) {
	if result == nil {
		return "", false
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return "", false
	}
	return string(encoded), true
}

// itemStringFields are the string fields of a results item that carry
// multi-line tool text, and so are the ones a size cap applies to.
var itemStringFields = []string{"content", "output", "stdout", "stderr"}

// trimToolResult bounds one tool result map. Each results item's long string
// fields are checked on their own, which is where tool text lives; the item is
// then checked again as a whole, because per-field caps let one item hold as
// many fields as it has times the cap. Results without a results array
// (external and MCP tools) fall back to the aggregate JSON text. The original
// result is never mutated, and nil means nothing was shortened.
func trimToolResult(ctx context.Context, pol *policy.Policy, tool string, result map[string]any) map[string]any {
	if items, ok := result["results"].([]any); ok {
		trimmed := make([]any, len(items))
		changed := false
		for i, item := range items {
			m, ok := item.(map[string]any)
			if !ok {
				trimmed[i] = item
				continue
			}
			copy := make(map[string]any, len(m)+2)
			for k, val := range m {
				copy[k] = val
			}
			itemChanged := false
			for _, field := range itemStringFields {
				text, ok := copy[field].(string)
				if !ok || text == "" {
					continue
				}
				verdict := pol.CheckToolResult(ctx, tool, text)
				if verdict.Kind != policy.Trim {
					continue
				}
				copy[field] = verdict.Text
				copy["truncated"] = true
				copy["note"] = verdict.Notice
				if field == "content" {
					markTruncatedAtLine(copy, lineCount(copy[field].(string)))
				}
				itemChanged = true
			}
			if boundItemAggregate(ctx, pol, tool, copy) {
				itemChanged = true
			}
			changed = changed || itemChanged
			trimmed[i] = copy
		}
		if !changed {
			return nil
		}
		out := make(map[string]any, len(result))
		for k, val := range result {
			out[k] = val
		}
		out["results"] = trimmed
		return out
	}
	out, ok := toolResultText(result)
	if !ok {
		return nil
	}
	if v := pol.CheckToolResult(ctx, tool, out); v.Kind == policy.Trim {
		return applyResultTrim(ctx, pol, tool, result, v, out)
	}
	return nil
}

// boundItemAggregate enforces the tool output cap on a results item as a whole,
// after the per-field pass. Per-field caps let an item with N text fields hold
// N times the cap, so the fields share one budget here: they are granted it in
// order and anything past it is trimmed. It reports whether it shortened the
// item and mutates it in place, since the caller already copied it.
func boundItemAggregate(ctx context.Context, pol *policy.Policy, tool string, item map[string]any) bool {
	fields := make([]string, 0, len(itemStringFields))
	combined := make([]string, 0, len(itemStringFields))
	for _, field := range itemStringFields {
		if text, ok := item[field].(string); ok && text != "" {
			fields = append(fields, field)
			combined = append(combined, text)
		}
	}
	// A single field was already checked against the cap on its own.
	if len(fields) < 2 {
		return false
	}
	verdict := pol.CheckToolResult(ctx, tool, strings.Join(combined, "\n"))
	if verdict.Kind != policy.Trim {
		return false
	}
	budget := verdict.Keep
	changed := false
	for _, field := range fields {
		text := item[field].(string)
		tokens := pol.CountTokens(ctx, text)
		if tokens <= budget {
			budget -= tokens
			continue
		}
		item[field] = pol.TrimTokens(ctx, text, budget)
		item["truncated"] = true
		item["note"] = verdict.Notice
		if field == "content" {
			markTruncatedAtLine(item, lineCount(item[field].(string)))
		}
		budget = 0
		changed = true
	}
	return changed
}

// markTruncatedAtLine records where a trimmed read resumes: the last line kept,
// given the item's startLine, and appends that resume point to the note so the
// model can page the rest of the file in one follow-up read. kept is the number
// of lines the trimmed content still holds.
func markTruncatedAtLine(item map[string]any, kept int) {
	// startLine arrives as a float64: the tool handler's typed result is
	// marshalled and decoded into map[string]any by ADK, so every JSON number
	// comes back as float64 here.
	start, ok := asInt(item["startLine"])
	if !ok || start < 1 {
		start = 1
	}
	last := start + kept - 1
	item["truncatedAtLine"] = last
	if note, ok := item["note"].(string); ok && note != "" {
		item["note"] = fmt.Sprintf("%s Resume with startLine %d.", note, last+1)
	}
}

// lineCount counts the lines of text; empty text holds none.
func lineCount(text string) int {
	if text == "" {
		return 0
	}
	return len(strings.Split(strings.TrimSuffix(text, "\n"), "\n"))
}

// asInt reads a JSON number that may be a Go int or a float64 after a
// marshal/unmarshal round trip.
func asInt(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case float64:
		return int(v), true
	default:
		return 0, false
	}
}

// applyResultTrim shortens a flat result with no results array: the trimmed
// JSON is re-decoded when it still parses, otherwise the text lands in content.
// The original result is never mutated.
func applyResultTrim(_ context.Context, _ *policy.Policy, _ string, result map[string]any, v policy.Verdict, _ string) map[string]any {
	trimmed := v.Text
	var decoded map[string]any
	if err := json.Unmarshal([]byte(trimmed), &decoded); err == nil {
		decoded["truncated"] = true
		decoded["note"] = v.Notice
		return decoded
	}
	copy := make(map[string]any, len(result)+3)
	for k, val := range result {
		copy[k] = val
	}
	copy["content"] = trimmed
	copy["truncated"] = true
	copy["note"] = v.Notice
	return copy
}

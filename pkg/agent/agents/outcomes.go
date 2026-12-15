package agents

import (
	"context"
	"encoding/json"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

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
	status := "limited"
	if v.Scope == "permission" {
		status = "denied"
	}
	result := map[string]any{"status": status, "error": v.Notice, "limit": v.Limit, "scope": v.Scope}
	if v.Scope == "permission" {
		result["permission"] = "denied"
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

// parallelCallCount reports how many tool calls a model response requests.
func parallelCallCount(resp *model.LLMResponse) int {
	if resp == nil || resp.Content == nil {
		return 0
	}
	n := 0
	for _, part := range resp.Content.Parts {
		if part != nil && part.FunctionCall != nil {
			n++
		}
	}
	return n
}

// trimResponseCalls keeps the first keep tool calls of a model response and
// replaces the dropped ones with a notice part. The response is copied, never
// mutated in place.
func trimResponseCalls(ctx context.Context, pol *policy.Policy, resp *model.LLMResponse, keep int) *model.LLMResponse {
	if resp == nil || resp.Content == nil {
		return resp
	}
	out := *resp
	parts := make([]*genai.Part, 0, len(resp.Content.Parts)+1)
	seen, dropped := 0, 0
	for _, part := range resp.Content.Parts {
		if part != nil && part.FunctionCall != nil {
			seen++
			if seen > keep {
				dropped++
				continue
			}
		}
		parts = append(parts, part)
	}
	if dropped > 0 {
		parts = append(parts, &genai.Part{Text: pol.Notice("step", "maxToolCalls", "", "extra tool calls were dropped")})
	}
	content := *resp.Content
	content.Parts = parts
	out.Content = &content
	return &out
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

// applyResultTrim shortens the string fields of an existing results array in
// place, copying as it goes, so the tool's declared {results: [...]} shape
// survives the trim. Each trimmed item is marked truncated with a note and the
// items are kept in order. Results without a results array (external and MCP
// tools) fall back to a flat content/truncated/note map. The original result
// is never mutated.
func applyResultTrim(ctx context.Context, pol *policy.Policy, tool string, result map[string]any, v policy.Verdict, out string) map[string]any {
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
			for _, field := range []string{"content", "output", "stdout", "stderr"} {
				text, ok := copy[field].(string)
				if !ok || text == "" {
					continue
				}
				if verdict := pol.CheckToolResult(ctx, tool, text); verdict.Kind == policy.Trim {
					copy[field] = pol.TrimUnits(ctx, text, verdict.Keep, verdict.KeepUnit)
					copy["truncated"] = true
					copy["note"] = verdict.Notice
					changed = true
				}
			}
			trimmed[i] = copy
		}
		if !changed {
			// Nothing to shorten: return the original map untouched.
			return result
		}
		out := make(map[string]any, len(result))
		for k, val := range result {
			out[k] = val
		}
		out["results"] = trimmed
		return out
	}
	trimmed := pol.TrimUnits(ctx, out, v.Keep, v.KeepUnit)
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

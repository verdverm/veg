package agents

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/policy"
	"github.com/verdverm/veg/pkg/agent/tools/filesys"
)

// injectProjectContext handles file paths touched by the latest tool response.
// Document contents are returned in tool history, not session key-value state.
func injectProjectContext(ctx agent.Context, pol *policy.Policy, agt config.Agent, sess *Session, req *model.LLMRequest) error {
	if sess == nil || sess.CanonicalSession == nil || req == nil {
		return nil
	}
	if sess.InjectedContextFiles == nil {
		sess.InjectedContextFiles = make(map[string]bool)
	}

	// The assembled request is the live tool history: it is exactly what the
	// model is about to see. Callback contexts carry no session, and reading
	// history does not need one.
	touched, globMatches := latestToolPaths(req.Contents)
	selected := make(map[string]struct{})
	for _, name := range touched {
		selectNestedInstructions(agt, name, selected)
	}
	for _, name := range globMatches {
		selectContextPath(name, selected)
	}
	for name := range selected {
		if sess.InjectedContextFiles[name] {
			delete(selected, name)
		}
	}
	if len(selected) == 0 {
		return nil
	}

	paths := make([]string, 0, len(selected))
	for name := range selected {
		paths = append(paths, name)
	}
	sort.Strings(paths)
	// Injection is a batch of whole-file reads of its own, so it is bounded by
	// the batch limit. Files past the cap are not injected, and the model is
	// told how many matched so it can read the rest itself.
	total := len(paths)
	maxBatch := pol.BatchSize("fs_read", total)
	if total > maxBatch {
		paths = paths[:maxBatch]
	}
	if len(paths) == 0 {
		return nil
	}
	requests := make([]filesys.ReadRequest, len(paths))
	for i, name := range paths {
		requests[i] = filesys.ReadRequest{Path: name}
	}
	results := filesys.ReadFilesForContext(ctx, pol, "fs_read", requests)

	responseMap, err := toolResponseMap(results)
	if err != nil {
		return fmt.Errorf("while encoding project context response: %w", err)
	}
	if len(paths) < total {
		// Say what was left out so the model can page the rest itself rather
		// than believe it has seen every matching file.
		responseMap["droppedCount"] = total - len(paths)
		responseMap["note"] = fmt.Sprintf("%d matching files were not injected: the fs_read maxBatchSize limit is %d", total-len(paths), maxBatch)
	}
	if trimmed := trimToolResult(ctx, pol, "fs_read", responseMap); trimmed != nil {
		responseMap = trimmed
	}

	callID := uuid.NewString()
	callContent := &genai.Content{
		Role: genai.RoleModel,
		Parts: []*genai.Part{{FunctionCall: &genai.FunctionCall{
			ID:   callID,
			Name: "fs_read",
			Args: map[string]any{"requests": requests},
		}}},
	}
	responseContent := &genai.Content{
		Role: genai.RoleModel,
		Parts: []*genai.Part{{FunctionResponse: &genai.FunctionResponse{
			ID:       callID,
			Name:     "fs_read",
			Response: responseMap,
		}}},
	}

	// The canonical session handle was kept by PreparePrompt, so there is no
	// Get-by-identity here: the service appends through the kept handle.
	agentSession := sess.CanonicalSession

	// Tagged as injected so accounting does not bill veg's own context reads
	// as model steps or tool calls. The model never requested them.
	callEvent := &session.Event{
		ID:             uuid.NewString(),
		InvocationID:   ctx.InvocationID(),
		Author:         ctx.AgentName(),
		Branch:         ctx.Branch(),
		Timestamp:      time.Now().UTC(),
		Content:        callContent,
		CustomMetadata: map[string]any{policy.InjectedContextKey: true},
	}
	if err := sess.Service.AppendEvent(ctx, agentSession, callEvent); err != nil {
		return fmt.Errorf("while appending project context call: %w", err)
	}
	responseEvent := &session.Event{
		ID:             uuid.NewString(),
		InvocationID:   ctx.InvocationID(),
		Author:         ctx.AgentName(),
		Branch:         ctx.Branch(),
		Timestamp:      time.Now().UTC(),
		Content:        responseContent,
		CustomMetadata: map[string]any{policy.InjectedContextKey: true},
	}
	if err := sess.Service.AppendEvent(ctx, agentSession, responseEvent); err != nil {
		return fmt.Errorf("while appending project context response: %w", err)
	}
	for _, name := range paths {
		sess.InjectedContextFiles[name] = true
	}

	// Request contents were assembled before this callback, so add the same
	// persisted interaction to the request that is about to be sent.
	req.Contents = append(req.Contents, callContent, responseContent)
	return nil
}

// latestToolPaths inspects the final content of the assembled request, which
// carries the most recent tool responses when the model is called mid-turn.
func latestToolPaths(contents []*genai.Content) (touched, globMatches []string) {
	if len(contents) == 0 {
		return nil, nil
	}
	content := contents[len(contents)-1]
	if content == nil {
		return nil, nil
	}
	for _, part := range content.Parts {
		response := part.FunctionResponse
		if response == nil {
			continue
		}
		switch response.Name {
		case "fs_read":
			var results filesys.ReadResults
			if decodeToolResponse(response.Response, &results) {
				for _, result := range results.Results {
					touched = appendSuccessfulPath(touched, result.Path, result.Status)
				}
			}
		case "fs_list":
			var results filesys.ListResults
			if decodeToolResponse(response.Response, &results) {
				for _, result := range results.Results {
					touched = appendSuccessfulPath(touched, result.Path, result.Status)
				}
			}
		case "fs_grep":
			var results filesys.GrepResults
			if decodeToolResponse(response.Response, &results) {
				for _, result := range results.Results {
					touched = appendSuccessfulPath(touched, result.Path, result.Status)
					if result.Status == "ok" {
						touched = append(touched, grepOutputPaths(result.Output)...)
					}
				}
			}
		case "fs_write":
			var results filesys.WriteResults
			if decodeToolResponse(response.Response, &results) {
				for _, result := range results.Results {
					touched = appendSuccessfulPath(touched, result.Path, result.Status)
				}
			}
		case "fs_edit":
			var results filesys.EditResults
			if decodeToolResponse(response.Response, &results) {
				for _, result := range results.Results {
					touched = appendSuccessfulPath(touched, result.Path, result.Status)
				}
			}
		case "fs_del":
			var results filesys.DeleteResults
			if decodeToolResponse(response.Response, &results) {
				for _, result := range results.Results {
					touched = appendSuccessfulPath(touched, result.Path, result.Status)
				}
			}
		case "fs_glob":
			var results filesys.GlobResults
			if decodeToolResponse(response.Response, &results) {
				for _, result := range results.Results {
					if result.Status == "ok" {
						globMatches = append(globMatches, strings.Split(result.Output, "\n")...)
					}
				}
			}
		}
	}
	return touched, globMatches
}

func grepOutputPaths(output string) []string {
	var paths []string
	for _, line := range strings.Split(output, "\n") {
		if colon := strings.Index(line, ":"); colon > 0 {
			paths = append(paths, cleanEnvironmentPath(line[:colon]))
		}
	}
	return paths
}

func appendSuccessfulPath(paths []string, name, status string) []string {
	if status == "ok" {
		return append(paths, cleanEnvironmentPath(name))
	}
	return paths
}

func selectNestedInstructions(agt config.Agent, readPath string, selected map[string]struct{}) {
	for name := range agt.Project.ContextFiles {
		name = cleanEnvironmentPath(name)
		dir := path.Dir(name)
		if dir == "." || path.Base(name) != "AGENTS.md" {
			continue
		}
		if readPath == dir || strings.HasPrefix(readPath, dir+"/") {
			selectContextPath(name, selected)
		}
	}
}

func selectContextPath(name string, selected map[string]struct{}) {
	name = cleanEnvironmentPath(name)
	if name == "" || name == "." || name == "... results truncated" {
		return
	}
	if path.Dir(name) == "." && path.Base(name) == "AGENTS.md" {
		return
	}
	selected[name] = struct{}{}
}

func cleanEnvironmentPath(name string) string {
	return strings.TrimPrefix(path.Clean("/"+strings.TrimSpace(name)), "/")
}

func decodeToolResponse(response map[string]any, target any) bool {
	encoded, err := json.Marshal(response)
	if err != nil {
		return false
	}
	return json.Unmarshal(encoded, target) == nil
}

func toolResponseMap(results any) (map[string]any, error) {
	encoded, err := json.Marshal(results)
	if err != nil {
		return nil, err
	}
	var response map[string]any
	if err := json.Unmarshal(encoded, &response); err != nil {
		return nil, err
	}
	return response, nil
}

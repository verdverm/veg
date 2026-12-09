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
	"github.com/verdverm/veg/pkg/agent/tools/filesys"
	"github.com/verdverm/veg/pkg/agent/tools/limits"
)

// injectProjectContext handles file paths touched by the latest tool response.
// Document contents are returned in tool history, not session key-value state.
func injectProjectContext(ctx agent.Context, agt config.Agent, sess *Session, req *model.LLMRequest) error {
	if sess == nil || sess.Service == nil || req == nil {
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
	// the batch limit and the per-turn output budget. Excess files are simply
	// not injected; the model never learns of them.
	if err := limits.CheckBatch("context_injection", len(paths)); err != nil {
		paths = paths[:limits.Get().MaxBatchRequests]
	}
	if len(paths) == 0 {
		return nil
	}
	requests := make([]filesys.ReadRequest, len(paths))
	for i, name := range paths {
		requests[i] = filesys.ReadRequest{Path: name}
	}
	results := filesys.ReadFilesForContext(ctx, "fs_read", requests)

	responseMap, err := toolResponseMap(results)
	if err != nil {
		return fmt.Errorf("while encoding project context response: %w", err)
	}
	size, err := json.Marshal(responseMap)
	if err != nil {
		return fmt.Errorf("while sizing project context response: %w", err)
	}
	if err := limits.RecordOutput(ctx.InvocationID(), len(size)); err != nil {
		return nil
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
		Role: genai.RoleUser,
		Parts: []*genai.Part{{FunctionResponse: &genai.FunctionResponse{
			ID:       callID,
			Name:     "fs_read",
			Response: responseMap,
		}}},
	}

	// Persisting injected files is the only reason this callback touches the
	// session service, and it is rare. A callback context carries no session,
	// so fetch a fresh one: it also carries the current update time that
	// AppendEvent's stale-session check compares against.
	resp, err := sess.Service.Get(ctx, &session.GetRequest{
		AppName:   ctx.AppName(),
		UserID:    ctx.UserID(),
		SessionID: ctx.SessionID(),
	})
	if err != nil {
		return fmt.Errorf("while fetching session for project context: %w", err)
	}
	if resp == nil || resp.Session == nil {
		return fmt.Errorf("while fetching session for project context: session not found")
	}
	agentSession := resp.Session

	callEvent := &session.Event{
		ID:           uuid.NewString(),
		InvocationID: ctx.InvocationID(),
		Author:       ctx.AgentName(),
		Branch:       ctx.Branch(),
		Timestamp:    time.Now().UTC(),
		Content:      callContent,
	}
	if err := sess.Service.AppendEvent(ctx, agentSession, callEvent); err != nil {
		return fmt.Errorf("while appending project context call: %w", err)
	}
	responseEvent := &session.Event{
		ID:           uuid.NewString(),
		InvocationID: ctx.InvocationID(),
		Author:       "user",
		Branch:       ctx.Branch(),
		Timestamp:    time.Now().UTC(),
		Content:      responseContent,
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

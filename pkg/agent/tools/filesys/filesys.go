package filesys

import (
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	"github.com/verdverm/veg/pkg/agent/consts"
	"github.com/verdverm/veg/pkg/agent/policy"
	"github.com/verdverm/veg/pkg/agent/services/environ"
)

type FilesysPathArgs struct {
	Path string `json:"path"` // filesystem path
}

type FilesysResult struct {
	Path   string `json:"path"`            // filesystem path
	Status string `json:"status"`          // "ok", "error", or "denied"
	Error  string `json:"error,omitempty"` // the error message if present
}

type ReadRequest struct {
	Path      string `json:"path"`
	StartLine int    `json:"startLine,omitempty"`
	EndLine   int    `json:"endLine,omitempty"`
}

type ReadResult struct {
	Index     int    `json:"index"`
	Path      string `json:"path"`
	Content   string `json:"content,omitempty"`
	StartLine int    `json:"startLine,omitempty"`
	EndLine   int    `json:"endLine,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	// TruncatedAtLine is the last line included in Content. When Truncated is
	// set, the next read resumes at TruncatedAtLine+1.
	TruncatedAtLine int    `json:"truncatedAtLine,omitempty"`
	Status          string `json:"status"`
	Error           string `json:"error,omitempty"`
	Note            string `json:"note,omitempty"`
}

type ReadArgs struct {
	Requests []ReadRequest `json:"requests"`
}

type ReadResults struct {
	Results []ReadResult `json:"results"`
}

// readResultFromRange fills a ReadResult from the raw environment read. The
// original content is kept; callers higher up decide what the model sees.
func readResultFromRange(index int, name string, content environ.FileRange) ReadResult {
	result := ReadResult{
		Index:     index,
		Path:      name,
		Content:   content.Content,
		StartLine: content.StartLine,
		EndLine:   content.EndLine,
		Truncated: content.Truncated,
		Status:    "ok",
	}
	if content.Truncated {
		result.TruncatedAtLine = content.EndLine
	}
	return result
}

type ListRequest struct {
	Path string `json:"path"`
}

type ListResult struct {
	Index  int    `json:"index"`
	Path   string `json:"path"`
	Output string `json:"output"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	Note   string `json:"note,omitempty"`
}

type ListArgs struct {
	Requests []ListRequest `json:"requests"`
}

type ListResults struct {
	Results []ListResult `json:"results"`
}

type GlobRequest struct {
	Glob string `json:"glob"`
}

type GlobResult struct {
	Index  int    `json:"index"`
	Glob   string `json:"glob"`
	Output string `json:"output"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	Note   string `json:"note,omitempty"`
}

type GlobArgs struct {
	Requests []GlobRequest `json:"requests"`
}

type GlobResults struct {
	Results []GlobResult `json:"results"`
}

type GrepRequest struct {
	Path   string `json:"path,omitempty"`
	Glob   string `json:"glob,omitempty"`
	Regexp string `json:"regexp"`
}

type GrepResult struct {
	Index  int    `json:"index"`
	Path   string `json:"path"`
	Output string `json:"output"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	Note   string `json:"note,omitempty"`
}

type GrepArgs struct {
	Requests []GrepRequest `json:"requests"`
}

type GrepResults struct {
	Results []GrepResult `json:"results"`
}

type WriteRequest struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type WriteResult struct {
	Index  int    `json:"index"`
	Path   string `json:"path"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type WriteArgs struct {
	Requests []WriteRequest `json:"requests"`
}

type WriteResults struct {
	Results []WriteResult `json:"results"`
}

type EditRequest struct {
	Path  string           `json:"path"`
	Edits []environ.EditOp `json:"edits"`
}

type EditResult struct {
	Index     int    `json:"index"`
	Path      string `json:"path"`
	Content   string `json:"content"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Note      string `json:"note,omitempty"`
}

type EditArgs struct {
	Requests []EditRequest `json:"requests"`
}

type EditResults struct {
	Results []EditResult `json:"results"`
}

type DeleteRequest struct {
	Path string `json:"path"`
}

type DeleteResult struct {
	Index  int    `json:"index"`
	Path   string `json:"path"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type DeleteArgs struct {
	Requests []DeleteRequest `json:"requests"`
}

type DeleteResults struct {
	Results []DeleteResult `json:"results"`
}

func batchUsage(f func() policy.Usage) policy.Usage {
	if f != nil {
		return f()
	}
	return policy.Usage{}
}

func listEntryPaths(base string, entries []environ.DirEntry) []string {
	paths := make([]string, len(entries))
	for i, entry := range entries {
		paths[i] = path.Join(base, entry.Name)
	}
	return paths
}

func filesysError(path string, err error) FilesysResult {
	fmt.Println("Filesys.ERROR:", path, err)
	return FilesysResult{Path: path, Status: "error", Error: err.Error()}
}

func getAndCheckCurrEnv(ctx agent.Context) (string, error) {
	currUri, err := ctx.State().Get("currEnv")
	if err != nil {
		return "", fmt.Errorf("while getting currEnv from state: %w", err)
	}
	if currUri == nil {
		return "", fmt.Errorf("no environment, attach a filesystem or container")
	}
	currStr, ok := currUri.(string)
	if !ok {
		return "", fmt.Errorf("state.currEnv is not a string")
	}
	return currStr, nil
}

// ReadFiles executes ordered reads against the session's current environment.
func ReadFiles(ctx agent.Context, pol *policy.Policy, toolName string, requests []ReadRequest) ReadResults {
	return readFiles(ctx, pol, toolName, requests)
}

// ReadFilesForContext uses the same token-bounded output behavior for veg's
// internal context injection.
func ReadFilesForContext(ctx agent.Context, pol *policy.Policy, toolName string, requests []ReadRequest) ReadResults {
	return readFiles(ctx, pol, toolName, requests)
}

func readFiles(ctx agent.Context, pol *policy.Policy, toolName string, requests []ReadRequest) ReadResults {
	results := ReadResults{Results: make([]ReadResult, len(requests))}
	currUri, err := getAndCheckCurrEnv(ctx)
	for i, request := range requests {
		results.Results[i] = ReadResult{Index: i, Path: request.Path, Status: "ok"}
		if err != nil {
			results.Results[i].Status = "error"
			results.Results[i].Error = err.Error()
			continue
		}
		content, readErr := environ.Client().ReadFileRange(currUri, request.Path, request.StartLine, request.EndLine)
		if readErr != nil {
			results.Results[i].Status = "error"
			results.Results[i].Error = readErr.Error()
			continue
		}
		results.Results[i] = readResultFromRange(i, request.Path, content)
	}
	return results
}

func FilesysRead(name, description string, pol *policy.Policy, usage func() policy.Usage) (tool.Tool, error) {
	handler := func(ctx agent.Context, input ReadArgs) (ReadResults, error) {
		if v := pol.CheckBatch(name, len(input.Requests), batchUsage(usage)); !v.Allowed() {
			return ReadResults{}, &policy.VerdictError{Verdict: v}
		}
		return ReadFiles(ctx, pol, name, input.Requests), nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

func FilesysList(name, description string, pol *policy.Policy, usage func() policy.Usage) (tool.Tool, error) {
	handler := func(ctx agent.Context, input ListArgs) (ListResults, error) {
		if v := pol.CheckBatch(name, len(input.Requests), batchUsage(usage)); !v.Allowed() {
			return ListResults{}, &policy.VerdictError{Verdict: v}
		}
		results := ListResults{Results: make([]ListResult, len(input.Requests))}
		currUri, err := getAndCheckCurrEnv(ctx)
		for i, request := range input.Requests {
			results.Results[i] = ListResult{Index: i, Path: request.Path, Status: "ok"}
			if err != nil {
				results.Results[i].Status = "error"
				results.Results[i].Error = err.Error()
				continue
			}
			dirList, listErr := environ.Client().ReadDirectory(currUri, request.Path, false)
			if listErr != nil {
				results.Results[i].Status = "error"
				results.Results[i].Error = listErr.Error()
				continue
			}
			var output strings.Builder
			allowed, denied, strict := pol.FilterPaths(name, listEntryPaths(request.Path, dirList.Entries))
			if strict != nil {
				results.Results[i].Status = consts.StatusDenied
				results.Results[i].Error = policy.DenialMessage(*strict, "directory results were withheld")
				continue
			}
			allowedSet := make(map[string]bool, len(allowed))
			for _, p := range allowed {
				allowedSet[p] = true
			}
			for _, entry := range dirList.Entries {
				entryPath, _ := policy.NormalizePath(path.Join(request.Path, entry.Name))
				if allowedSet[entryPath] {
					fmt.Fprintln(&output, entry.Name)
				}
			}
			if len(denied) > 0 {
				results.Results[i].Error = fmt.Sprintf("permission filtered %d entries", len(denied))
			}
			results.Results[i].Output = output.String()
		}
		return results, nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

func FilesysGlob(name, description string, pol *policy.Policy, usage func() policy.Usage) (tool.Tool, error) {
	handler := func(ctx agent.Context, input GlobArgs) (GlobResults, error) {
		if v := pol.CheckBatch(name, len(input.Requests), batchUsage(usage)); !v.Allowed() {
			return GlobResults{}, &policy.VerdictError{Verdict: v}
		}
		results := GlobResults{Results: make([]GlobResult, len(input.Requests))}
		currUri, err := getAndCheckCurrEnv(ctx)
		for i, request := range input.Requests {
			results.Results[i] = GlobResult{Index: i, Glob: request.Glob, Status: "ok"}
			if err != nil {
				results.Results[i].Status = "error"
				results.Results[i].Error = err.Error()
				continue
			}
			matches, globErr := environ.Client().GlobDirectory(currUri, request.Glob, false)
			if globErr != nil {
				results.Results[i].Status = "error"
				results.Results[i].Error = globErr.Error()
				continue
			}
			if len(matches) > 100 {
				results.Results[i].Status = "error"
				results.Results[i].Error = "too many results, narrow your glob pattern"
				continue
			}
			matches, denied, strict := pol.FilterPaths(name, matches)
			if strict != nil {
				results.Results[i].Status = consts.StatusDenied
				results.Results[i].Error = policy.DenialMessage(*strict, "glob results were withheld")
				continue
			}
			if len(denied) > 0 {
				results.Results[i].Error = fmt.Sprintf("permission filtered %d matches", len(denied))
			}
			output := strings.Join(matches, "\n")
			if len(matches) > 0 {
				output += "\n"
			}
			results.Results[i].Output = output
		}
		return results, nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

func FilesysGrep(name, description string, pol *policy.Policy, usage func() policy.Usage) (tool.Tool, error) {
	handler := func(ctx agent.Context, input GrepArgs) (GrepResults, error) {
		if v := pol.CheckBatch(name, len(input.Requests), batchUsage(usage)); !v.Allowed() {
			return GrepResults{}, &policy.VerdictError{Verdict: v}
		}
		results := GrepResults{Results: make([]GrepResult, len(input.Requests))}
		currUri, err := getAndCheckCurrEnv(ctx)
		for i, request := range input.Requests {
			results.Results[i] = GrepResult{Index: i, Path: request.Path, Status: "ok"}
			if err != nil {
				results.Results[i].Status = "error"
				results.Results[i].Error = err.Error()
				continue
			}
			matches, grepErr := environ.Client().GrepDirectory(currUri, request.Path, request.Glob, request.Regexp, false)
			if grepErr != nil {
				results.Results[i].Status = "error"
				results.Results[i].Error = grepErr.Error()
				continue
			}
			var output strings.Builder
			deniedCount := 0
			for _, match := range matches {
				fp, _ := match.FilePath(ctx)
				d := pol.Authorize(name, fp)
				if d.Kind != policy.Allow && d.Kind != policy.Filter {
					results.Results[i].Status = consts.StatusDenied
					results.Results[i].Error = policy.DenialMessage(d, "grep results were withheld")
					break
				}
				if d.Kind != policy.Allow {
					deniedCount++
					continue
				}
				line, _ := match.LineNumber(ctx)
				text, _ := match.MatchedLines(ctx)
				fmt.Fprintf(&output, "%s:%d:%s\n", fp, line, text)
			}
			if results.Results[i].Status == consts.StatusDenied {
				continue
			}
			if deniedCount > 0 {
				results.Results[i].Error = fmt.Sprintf("permission filtered %d matches", deniedCount)
			}
			results.Results[i].Output = output.String()
		}
		return results, nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

// fileBatchTimeout bounds Dagger work for a single fs_edit/fs_write batch so a
// stalled engine call cannot hang the prompt forever.
const fileBatchTimeout = 90 * time.Second

// runFileBatch executes fn under a timeout and also selects on ctx/timeout
// completion directly, so the tool handler returns promptly even if the Dagger
// client does not unwind its HTTP/GraphQL call on cancellation. The goroutine's
// result channel is buffered so a late-finishing call exits without leaking.
func runFileBatch(ctx context.Context, fn func(context.Context) error) error {
	bctx, cancel := context.WithTimeout(ctx, fileBatchTimeout)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- fn(bctx)
	}()
	select {
	case err := <-done:
		return err
	case <-bctx.Done():
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("Dagger filesystem batch timed out after %s without responding; the environment was not updated to a new version, and earlier steps may not be published. Verify the target files before retrying, and retry with fewer/smaller requests", fileBatchTimeout)
	}
}

func FilesysEdit(name, description string, pol *policy.Policy, usage func() policy.Usage) (tool.Tool, error) {
	handler := func(ctx agent.Context, input EditArgs) (EditResults, error) {
		if v := pol.CheckBatch(name, len(input.Requests), batchUsage(usage)); !v.Allowed() {
			return EditResults{}, &policy.VerdictError{Verdict: v}
		}
		currUri, err := getAndCheckCurrEnv(ctx)
		if err != nil {
			return EditResults{}, err
		}
		requests := make([]environ.FileEditRequest, len(input.Requests))
		for i, request := range input.Requests {
			requests[i] = environ.FileEditRequest{Path: request.Path, Edits: request.Edits}
		}
		var nextUri string
		var contents []string
		if err := runFileBatch(ctx, func(bctx context.Context) error {
			var berr error
			nextUri, contents, berr = environ.Client().EditFilesContext(bctx, currUri, requests)
			return berr
		}); err != nil {
			return EditResults{}, err
		}
		if err := ctx.State().Set("currEnv", nextUri); err != nil {
			return EditResults{}, err
		}
		results := EditResults{Results: make([]EditResult, len(input.Requests))}
		for i, request := range input.Requests {
			results.Results[i] = EditResult{Index: i, Path: request.Path, Content: contents[i], Status: "ok"}
		}
		return results, nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

func FilesysWrite(name, description string, pol *policy.Policy, usage func() policy.Usage) (tool.Tool, error) {
	handler := func(ctx agent.Context, input WriteArgs) (WriteResults, error) {
		if v := pol.CheckBatch(name, len(input.Requests), batchUsage(usage)); !v.Allowed() {
			return WriteResults{}, &policy.VerdictError{Verdict: v}
		}
		currUri, err := getAndCheckCurrEnv(ctx)
		if err != nil {
			return WriteResults{}, err
		}
		requests := make([]environ.FileWriteRequest, len(input.Requests))
		for i, request := range input.Requests {
			requests[i] = environ.FileWriteRequest{Path: request.Path, Content: request.Content}
		}
		var nextUri string
		if err := runFileBatch(ctx, func(bctx context.Context) error {
			var berr error
			nextUri, berr = environ.Client().WriteFilesContext(bctx, currUri, requests)
			return berr
		}); err != nil {
			return WriteResults{}, err
		}
		if err := ctx.State().Set("currEnv", nextUri); err != nil {
			return WriteResults{}, err
		}
		results := WriteResults{Results: make([]WriteResult, len(input.Requests))}
		for i, request := range input.Requests {
			results.Results[i] = WriteResult{Index: i, Path: request.Path, Status: "ok"}
		}
		return results, nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

func FilesysMkdir(name, description string) (tool.Tool, error) {
	handler := func(ctx agent.Context, input FilesysPathArgs) (FilesysResult, error) {
		currUri, err := getAndCheckCurrEnv(ctx)
		if err != nil {
			return filesysError(input.Path, err), nil
		}
		nextUri, err := environ.Client().CreateDirectory(currUri, input.Path)
		if err != nil {
			return filesysError(input.Path, err), nil
		}
		if err = ctx.State().Set("currEnv", nextUri); err != nil {
			return filesysError(input.Path, err), nil
		}
		return FilesysResult{Status: "ok", Path: input.Path}, nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

type FilesysMoveArgs struct {
	Src string `json:"src"` // source path
	Dst string `json:"dst"` // destination path
}

func FilesysRename(name, description string) (tool.Tool, error) {
	handler := func(ctx agent.Context, input FilesysMoveArgs) (FilesysResult, error) {
		currUri, err := getAndCheckCurrEnv(ctx)
		if err != nil {
			return filesysError(input.Src, err), nil
		}
		nextUri, err := environ.Client().Move(currUri, input.Src, input.Dst, true)
		if err != nil {
			return filesysError(input.Src, err), nil
		}
		if err = ctx.State().Set("currEnv", nextUri); err != nil {
			return filesysError(input.Src, err), nil
		}
		return FilesysResult{Status: "ok", Path: input.Src}, nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

func FilesysCopy(name, description string) (tool.Tool, error) {
	handler := func(ctx agent.Context, input FilesysMoveArgs) (FilesysResult, error) {
		currUri, err := getAndCheckCurrEnv(ctx)
		if err != nil {
			return filesysError(input.Src, err), nil
		}
		nextUri, err := environ.Client().Copy(currUri, input.Src, input.Dst, true)
		if err != nil {
			return filesysError(input.Src, err), nil
		}
		if err = ctx.State().Set("currEnv", nextUri); err != nil {
			return filesysError(input.Src, err), nil
		}
		return FilesysResult{Status: "ok", Path: input.Src}, nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

func FilesysDel(name, description string, pol *policy.Policy, usage func() policy.Usage) (tool.Tool, error) {
	handler := func(ctx agent.Context, input DeleteArgs) (DeleteResults, error) {
		if v := pol.CheckBatch(name, len(input.Requests), batchUsage(usage)); !v.Allowed() {
			return DeleteResults{}, &policy.VerdictError{Verdict: v}
		}
		currUri, err := getAndCheckCurrEnv(ctx)
		if err != nil {
			return DeleteResults{}, err
		}
		paths := make([]string, len(input.Requests))
		for i, request := range input.Requests {
			paths[i] = request.Path
		}
		nextUri, err := environ.Client().DeleteFiles(currUri, paths)
		if err != nil {
			return DeleteResults{}, err
		}
		if err := ctx.State().Set("currEnv", nextUri); err != nil {
			return DeleteResults{}, err
		}
		results := DeleteResults{Results: make([]DeleteResult, len(input.Requests))}
		for i, request := range input.Requests {
			results.Results[i] = DeleteResult{Index: i, Path: request.Path, Status: "ok"}
		}
		return results, nil
	}
	return functiontool.New(functiontool.Config{
		Name:        name,
		Description: strings.TrimSpace(description),
	}, handler)
}

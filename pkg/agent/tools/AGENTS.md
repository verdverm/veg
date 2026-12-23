# Tools

This directory contains the tools available to agents. Tools are split into core capabilities and specialized integrations.

## Core Capabilities

### Filesystem (`filesys/`)
File manipulation tools interacting with the agent's environment (`environ.Client()`).

- **Tools**: `fs_read`, `fs_list`, `fs_glob`, `fs_grep`, `fs_write`, `fs_edit`, `fs_del` (Names derived from implementation, exposed as function tools).
- **Implementation**: `filesys/filesys.go`

```go
// Example: FilesysRead
func FilesysRead(name, description string) (tool.Tool, error) {
    handler := func(ctx agent.Context, input FilesysPathArgs) (FilesysResult, error) {
        // ... gets content from environ.Client().ReadFile ...
        return FilesysResult{Path: input.Path, Status: "ok"}, nil
    }
    // ...
}

type FilesysResult struct {
	Path   string `json:"path"`            // filesystem path
	Status string `json:"status"`          // "ok" or "error"
	Error  string `json:"error,omitempty"` // the error message if present
}
```

### Execution (`exec/`)
Runs shell scripts or commands in the attached environment.

- **Tools**: `exec`
- **Implementation**: `exec/exec.go`

```go
type ExecArgs struct {
	Script string `json:"script"` // command or script to run
}
type ExecResult struct {
	ExitCode int    `json:"exitCode"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	Status   string `json:"status"`          // "ok" or "error"
	Error    string `json:"error,omitempty"` // error message if there is an error
}
```

### Cache (`cache/`)
Manages the agent's persistent key/value state.

- **Tools**: `cache_write`, `cache_remove`, `cache_edit`
- **Implementation**: `cache/cache.go`

```go
type CacheEditArgs struct {
	Key string `json:"key"` // path to a file
	Old string `json:"old_string"`
	New string `json:"new_string"`
	Exp int    `json:"expected replacements"` // defaults to 1 if not set
}
```

### Mathy (`mathy.go`)
Simple arithmetic tools for demonstration/testing.
- **Tools**: `sum`, `sub`

### Limits (`limits/`)
Shared guardrail used by the tools and the agent callbacks.

- **Implementation**: `limits/limits.go`
- Resolves nested `config.Limits` into immutable per-agent policies passed directly to tools and callbacks.
- `CheckBatch(tool, n, usage)` / `CheckToolResult` bound request arrays and return token-limited `Verdict` outcomes (with kept `Text` and truncation metadata) plus composed guidance; handler batch refusals carry the verdict in `*policy.VerdictError`.
- Event, turn, and session callbacks enforce message/tool-call/work budgets; durable events provide session-wide usage accounting. `maxTurns` counts the current invocation's user event, which the runner appends before `BeforeAgent` runs.
- ADK's callback and tool contexts return nil from `Session()`, so the policy takes a `SessionFetcher` (built with `limits.SessionServiceFetcher` over the session service) and reads the fetched event list. A nil fetcher falls back to the context's own session; a failing lookup degrades to no history.
- `GuardToolCall` rejects excess calls before side effects; `GuardBatchArgs` / `GuardToolResult` cover built-in and external tools.
- The per-turn tool output budget charges the tokens retained after truncation, so one oversized result does not empty the rest of the turn.
- Token counts come from `CountTokens`; the `provider: "http"` tokenizer counts at the model's `/tokenize` endpoint and falls back to the embedded local codec when the call fails. A codec that fails to load degrades to a byte-based tokenizer instead of a nil codec.

### Permissions (`permissions/`)
Permissions use selector maps containing ordered `[pattern, effect]` pairs to authorize `fs_*` and `exec`. Selector precedence is `*`, `fs_*`, `fs_ro`/`fs_rw`, then the exact tool; later rules override earlier rules at the same filesystem specificity, while strict denies win within that tier. Only selectors with patterns for a tool restrict it, so configuring `exec` never touches filesystem tools and `features` alone arms no pattern policy. `fs_ro` covers `fs_read`, `fs_list`, `fs_glob`, and `fs_grep`; `fs_rw` covers `fs_write`, `fs_edit`, and `fs_del`. Effects are `allow`, `deny-strict` (alias `deny`), and `deny-filter`; `ask` is not supported. An empty policy preserves allow-all behavior, while a tool that does have applicable patterns denies unmatched resources.

Filesystem rules use doublestar globs and exec rules use Go regular expressions. `fs_list`, `fs_glob`, and `fs_grep` also enforce policy on discovered paths. Exec inspects actual Dagger changes before publishing them to session state; filtered policies execute scripts one at a time and stop at a denied change.

Exec permission checks are not a sandbox or rollback: commands have already run, and network, process, secret, mount, and external side effects are not undone.

## Specialized Integrations

### [Browser](browser/AGENTS.md)
TypeScript-based Playwright browser automation.

### [MCP](mcp/AGENTS.md)
Integrations with the Model Context Protocol (Github, Tavily, Local).

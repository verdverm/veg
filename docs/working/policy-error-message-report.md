# Agent policy error messages — current state

This report describes the error and refusal messages the agent policy system
produces today: what each message says, which code path produces it, when it
fires, what the language model and the terminal user actually see (§6.1), and
which of those messages have test coverage. It is a description of the current
code, not a plan. No recommendations are made here.

All paths are relative to the repository root.

Documentation references:

- `docs/user/agent/policy.md`
- `docs/devs/agent/policy.md`
- `docs/refs/adk`

Code references:

- `pkg/agent/policy/` — `limits.go`, `permissions.go`, `shell.go`, `guidance.go`,
  `verdict.go`, `compile.go`, `accounting.go`, `tokenizer.go`
- `pkg/agent/agents/` — `cue.go` (callbacks), `outcomes.go` (result shaping),
  `context.go` (context injection), `session.go`
- `pkg/agent/tools/filesys/filesys.go`, `pkg/agent/tools/exec/exec.go`,
  `pkg/agent/tools/exec/filtered.go`
- `pkg/agent/config/policy.go`, `pkg/agent/config/types.go`,
  `pkg/agent/runtime/backfill.go`, `pkg/agent/consts/consts.go`
- `pkg/agent/services/session/session.go`
- Configuration and schema: `.veg/policy.cue`, `schemas/agentic/policy.cue`
- Host framework: `.extern/adk/internal/llminternal/base_flow.go`,
  `.extern/adk/internal/toolinternal/tool.go`
- Tool registration and terminal rendering: `pkg/agent/agents/cue.go:266-296`
  (`buildTools`), `pkg/agent/cmd/tui/components/messages/`

---

## 1. The pieces involved

Every message traced here is text handed to the *model*: a tool result map, a
model-role content part, or a function-response `error` string. Vocabulary is
the agent loop's own — an *invocation* is one user prompt, a *step* is one model
round trip, a *function response* is the result of one tool call — and
`TurnComplete: true` is the framework flag that ends the turn. How those
strings reach the operator is covered in §6.1; beyond that, the TUI has
display-only text of its own (`tool_fs_read.go:20-21` appends ` truncated` when
a result carries `truncated: true`, `tool_layout.go:189-190` prints
`... output truncated; ctrl+o for full output`) that the policy system does not
produce.

<!-- where are these files? full relative paths are required -->

An agent runs under one compiled, immutable policy containing four groups:
**limits** (session, turn, step, tools), **permissions** (filesystem paths and
shell commands), **guidance** (free text appended to limit notices), and
**trim** (how many tokens of an over-limit result to keep).

The policy is compiled once per agent in
`pkg/agent/agents/cue.go:174` (`buildAgentWithPrompt`) and handed to the ADK
callbacks and tool constructors.

A policy check does not raise an error. It returns a *verdict* or a *decision*:

<!-- that there are two words and sets for the same concept is an issue - this needs to be consolidated -->

| Type | Values | Produced by |
| --- | --- | --- |
| `policy.Verdict.Kind` | `Allow`, `Deny`, `Trim`, `Stop` (`pkg/agent/policy/verdict.go:10-16`) | `CheckSession`, `CheckModelResponse`, `CheckParallelCalls`, `CheckToolCall`, `CheckToolLimits`, `CheckToolResult` |
| `policy.Decision` | allowed, filtered, or denied, plus the matched rule (`pkg/agent/policy/permissions.go:97-105`) | `Authorize`, `FilterPaths`, `planBatch`, `AuthorizeExecPaths` |

A verdict carries both a `Detail` (the reason sentence) and a `Notice` (the
finished string the model will read), set in `pkg/agent/policy/guidance.go:88-94` (`notice`) and
`pkg/agent/policy/guidance.go:102-113` (`deny`). A permission
decision is turned into text only by `DenialMessage`
(`pkg/agent/policy/permissions.go:297-303`).

The party that *applies* the outcome decides where the text lands:
`pkg/agent/agents/cue.go:314-426` (`addCallbacks`) maps callbacks to result maps and
terminal responses; `pkg/agent/agents/outcomes.go` shapes the maps; the tool
handlers in `pkg/agent/tools/filesys/filesys.go` and
`pkg/agent/tools/exec/exec.go` return typed results or Go errors; ADK turns a
returned Go error into a `{"error": <text>}` function response (see §6).

---

## 2. The two message formats

<!--
- we need consistency and consolidation
- we need more verbose and informative messages, this requires *both* runtime information and user configured feedback message partial content, veg is not in the place to decide what to tell the agent in order to correct behavior.
- notably, shell feature violations lack clear feedback about what was wrong
- there is a similar problem for tool schema violations, we need a way for users to provide some of the content
-->

### 2.1 Limit notices — `policy.notice`

There is exactly one formatter for limit text, `pkg/agent/policy/guidance.go:88-94`:

```text
limit exceeded (<limit>): <detail>. <configured guidance>
```

- `<limit>` is a field name such as `maxTurns`, `maxSteps`, `maxOutputTokens`,
  `maxToolCalls`, or `maxBatchSize`.
- `<detail>` is a sentence assembled at the check site (§3).
- A period is appended after the detail by the formatter.
- `<configured guidance>` is included only when the project or agent policy set
  a guidance string for that scope, limit, and (for tool limits) the current
  tool's resolved selector. There is no built-in guidance sentence; an
  unconfigured policy produces the bare `limit exceeded (...): detail.` form.
- Guidance resolution is `pkg/agent/policy/guidance.go:12-57`
  (`customGuidance`): tool defaults first, then `*`, `fs_*`, `fs_ro`/`fs_rw`,
  then the exact tool, with the most specific non-empty string winning.
  Session/turn `maxTurns` and `maxSteps` resolve from their dedicated fields;
  other session/turn/step limits resolve from the corresponding scope fields.
- **Tool guidance is consulted for any non-empty tool name, regardless of
  scope** (`pkg/agent/policy/guidance.go:14-23`). Two notices outside the tools
  scope pass a tool name and therefore inherit tool guidance when their own
  scope has none: `LimitText` uses scope `step`, tool `model`
  (`pkg/agent/policy/limits.go:91-93`), and the turn-scope call denial in
  `CheckToolLimits` uses scope `turn`, tool `<tool name>`
  (`pkg/agent/policy/limits.go:247`). A policy that configures only
  `guidance.tools.maxOutputTokens`, or a `*` selector rule for it, produces a
  step notice ending in that tools sentence, and the same for a turn call
  denial. The direct scope field for `step`/`turn` wins only when it is
  non-empty, because the switch in `customGuidance` assigns over the tool result
  only when `guidanceForLimit` returns something.

The repository's own `.veg/policy.cue:35-57` configures guidance for every limit
in the schema, so notices produced while working in this repo always end with an
instructional sentence such as (guidance strings from `.veg/policy.cue:52`, and
`.veg/policy.cue:49`):

```text
limit exceeded (maxOutputTokens): fs_read tool result kept 4000 of 6364 tokens, 2364 tokens remaining. Reply with a more targeted request: narrow glob/grep patterns, name specific paths, batch at most maxBatchSize items, and read line ranges (startLine/endLine) instead of whole files.
limit exceeded (maxToolCalls): kept 9 of 10 tool calls, 1 dropped. Request fewer tool calls in one response; batch fewer items or do the rest next step.
```

### 2.2 Permission denial messages — `policy.DenialMessage`

One formatter serves every permission refusal,
`pkg/agent/policy/permissions.go:297-303`:

```text
permission denied: <tool> resource "<resource>" matched <effect> rule "<pattern>"; <detail>; choose an allowed resource or ask the user to change the policy
```

<!-- These are definitely some of the more opaque errors - a lack of which rule was broken and no meaningful feedback about why or what is the appropriate method -->

- `<effect>` is the matched rule's effect as configured on the rule that decided
  the outcome: configured `deny` prints as `deny`, and `deny-strict`/`deny-filter`
  print as themselves. `Decision.apply` (`pkg/agent/policy/permissions.go:84-88`)
  copies `rule.PermissionRule` wholesale, and that `PermissionPattern.Effect`
  holds the raw configured value from
  `pkg/agent/config/types.go:120-136` (`ToolPermissions.UnmarshalJSON`).
  Compilation normalizes `deny` to `deny-strict` on its own `compiledRule.effect`
  field for matching purposes
  (`pkg/agent/policy/permissions.go:126-133`), not on the rule copied into the
  decision. All four *synthetic* pseudo-rules are constructed with
  `PermissionDenyStrict` and therefore always print `deny-strict`
  (`pkg/agent/policy/permissions.go:93`, `:190`, `:212`, `:386`).
- `<pattern>` is the configured pattern, or one of four synthetic pseudo-rules:
  `<unmatched>` (`pkg/agent/policy/permissions.go:91-94`, a governed tool whose
  patterns matched nothing), `<invalid shell script>`
  (`pkg/agent/policy/permissions.go:189-191`, a shell parse failure or a
  disabled shell feature), `<malformed resource>`
  (`pkg/agent/policy/permissions.go:211-213`, empty or NUL-containing filesystem
  path), or `<malformed arguments>` (`pkg/agent/policy/permissions.go:386-387`, a
  batch without a usable `requests` list).
- `<detail>` is supplied by the call site and varies widely (§4).
- The trailing sentence `choose an allowed resource or ask the user to change
  the policy` is fixed and unconditional (`pkg/agent/policy/permissions.go:302`),
  including for post-exec changed-path denials where the command has already run
  and for malformed input.

The resource is the raw requested path for filesystem tools (the normalized path
is assigned only after `NormalizePath` succeeds,
`pkg/agent/policy/permissions.go:208-213`), the full script for `exec` command
pattern denials (`pkg/agent/policy/permissions.go:194-200`), and a changed file
path for post-exec denials (`pkg/agent/policy/permissions.go:334-352`).

---

## 3. Limit check sites and their exact detail text

Detail strings come from five functions in `pkg/agent/policy/limits.go`, plus two
auxiliary formatters. Every one is passed to `p.notice` (through `p.deny` or
`p.stop` in `pkg/agent/policy/guidance.go:102-119`) so the delivered text is the
§2.1 format with that detail.

### 3.1 `CheckSession` — invocation admission (BeforeAgent)

`pkg/agent/policy/limits.go:114-126`. Checks the committed session counters before
any model call. Returns `Stop`.

| Condition | Detail |
| --- | --- |
| `u.Session.Turns > maxTurns` | `session already has <turns> user/assistant turns, max is <max>` (`:117`) |
| `u.Session.Steps > maxSteps` | `session reached its <max> step budget` (`:120`) |
| `u.Session.OutputTokens > maxOutputTokens` | `session already used <used> output tokens, max is <max>` (`:123`) |

Note that the `maxSteps` detail states only the cap, not the observed value,
while the `maxTurns` and `maxOutputTokens` details state both. A zero cap
(`0`) is a real cap and produces the same shapes.

### 3.2 `CheckModelResponse` — response admission (AfterModel)

`pkg/agent/policy/limits.go:162-186`. Evaluates the not-yet-persisted response's
delta (one step plus provider candidate+thought tokens, `ResponseUsage` at
`pkg/agent/policy/limits.go:133-143`) added to committed usage. Returns `Stop`.

| Condition | Detail |
| --- | --- |
| session steps over | `session reached its <max> step budget` (`:169`, identical text to the `CheckSession` case) |
| turn steps over | `invocation reached <observed> steps, max is <max>` (`:172`) |
| session output tokens over | `session output exceeds <max> tokens` (`:175`) |
| turn output tokens over | `turn output exceeds <max> tokens` (`:178`) |
| pending calls would exceed session `maxToolCalls` | `session reached its <max> tool call/response pair budget` (`:183`) |

The two output-token details give only the cap. The session `maxSteps` detail
is the same string whether it came from admission or response admission, so the
message does not identify which check fired.

### 3.3 `CheckParallelCalls` — step-scope call count (AfterModel)

`pkg/agent/policy/limits.go:190-207`. Returns `Trim` when one response requests
more tool calls than `step.maxToolCalls`.

- `Detail` (`:204`): `response requested <n> tool calls, max is <max>; kept <keep>, <dropped> dropped`
- `Notice` (`:205`): the usual `limit exceeded (maxToolCalls): <Detail>. <guidance>`.

This notice is constructed and stored on the verdict, but the AfterModel
callback does not use it. `pkg/agent/agents/cue.go:417-418` passes only
`verdict.Keep` to `trimResponseCalls`, which builds a second, shorter detail and
re-formats the notice itself (`pkg/agent/agents/outcomes.go:129-132`). The
delivered text is therefore:

```text
limit exceeded (maxToolCalls): kept <keep> of <seen> tool calls, <dropped> dropped. <guidance>
```

The `max` value and the phrase `response requested ... tool calls, max is ...`
from the policy package never reach the model through the callback.

### 3.4 `CheckBatch` — tool handler batch guard

`pkg/agent/policy/limits.go:53-59`. Returns a Go `error` whose text is the limit
notice:

```text
limit exceeded (maxBatchSize): <tool> received <n> requests, max is <max>. <guidance>
```

It is the same detail `CheckToolLimits` uses for the callback path
(`pkg/agent/policy/limits.go:239`), but this one is an error string rather than a
structured verdict result. It is called on entry to the seven agent-attached
handler bodies: `pkg/agent/tools/filesys/filesys.go:263` (`fs_read`), `:276`
(`fs_list`), `:326` (`fs_glob`), `:374` (`fs_grep`), `:428` (`fs_edit`), `:460`
(`fs_write`), `:560` (`fs_del`), and `pkg/agent/tools/exec/exec.go:106`. Those
seven are exactly the constructors `buildTools` dispatches
(`pkg/agent/agents/cue.go:271-294`). `filesys.go` also defines `FilesysMkdir`
(`:490`), `FilesysRename` (`:516`), and `FilesysCopy` (`:537`); none calls
`CheckBatch`, and all three report errors through `filesysError`
(`pkg/agent/tools/filesys/filesys.go:209-212`), which returns a per-call
`FilesysResult` and also writes an unconditional `fmt.Println` to the process
output. On the normal path the BeforeTool callback has already refused an
over-cap batch, so the handler check only fires when a handler is invoked
without the callback having run.

### 3.5 `CheckToolLimits` — per-call and batch limits (BeforeTool)

`pkg/agent/policy/limits.go:236-250`. Returns `Deny`.

| Condition | Scope / limit | Detail |
| --- | --- | --- |
| batch over `tools.maxBatchSize` | `tools` / `maxBatchSize` | `<tool> received <n> requests, max is <max>` (`:239`) |
| per-tool calls over | `tools` / `maxToolCalls` | `<tool> call <n+1> exceeds the <max> per-tool limit` (`:243`) |
| turn calls over | `turn` / `maxToolCalls` | `<tool> call/response pair <n+1> exceeds the <max> per-turn limit` (`:247`) |

`<n+1>` is shown because the current call has not completed and is absent from
accounting. The reported `tool` is the tool being called, including in the turn
case where the limit counts all tools in the turn. The turn-scope row passes a
tool name into `notice`, so its guidance suffix is resolved from
`guidance.tools` and the tool's selectors before the `turn` fields (§2.1); a
policy with tool guidance but no `turn.maxToolCalls` guidance puts a tool-scope
sentence on a turn-scope denial.

### 3.6 `CheckToolResult` — output bounding (AfterTool)

`pkg/agent/policy/limits.go:259-287`. Returns `Trim` when either the tool's
`maxOutputTokens` or the resolved `trim` prefix is smaller than the result; the
smaller keep wins (`:260-278`).

```text
<tool> tool result kept <keep> of <original> tokens, <remaining> tokens remaining
```

`remaining` is the number of discarded tokens (`original - keep`, set at `:283`),
not budget left. The detail (`:284`) does not say which of the two caps caused
the trim, nor which value the cap had.

### 3.7 `LimitItemOutput` and `LimitText` — convenience wrappers

`pkg/agent/policy/limits.go:71-73` and `:91-93`, both delegating to `truncate` at
`:75-88`. These build notices with a different detail shape:

```text
<tool> <kind> output kept <kept> of <original> tokens
```

- `LimitItemOutput(ctx, tool, output)` uses `kind = "tool"` and the tool's
  resolved `maxOutputTokens`; the notice fires when `original > kept`
  (`pkg/agent/policy/limits.go:84-86`).
- `LimitText(ctx, text)` is the step-scope response-part bound: it passes tool
  `"model"` and `kind = "step"` (`pkg/agent/policy/limits.go:92`), producing
  `model step output kept <kept> of <original> tokens` and resolving guidance for
  scope `step`, limit `maxOutputTokens`, tool `"model"`. Because the tool name
  is non-empty, the tools-scope default and selector guidance are consulted
  first (§2.1), so this step notice can end with a `guidance.tools.maxOutputTokens`
  sentence.
- Neither reports `remaining`, and neither consults the `trim` prefix.
- `LimitText` is the formatter used by `trimResponseParts`
  (`pkg/agent/agents/outcomes.go:88`). `LimitItemOutput` has no production
  caller; it is referenced only by `pkg/agent/policy/limits_test.go:78`, `:96`,
  `:388`, `:401`, `:415`.

### 3.8 Trimming application and the appended resume hint

`trimToolResult` in `pkg/agent/agents/outcomes.go:161-217` applies the `Trim`
verdict:

- For each `results` item, each of `content`, `output`, `stdout`, `stderr`
  (`itemStringFields`, `pkg/agent/agents/outcomes.go:152`) is checked on its own
  text, the kept prefix replaces the field, and the item gets `truncated: true`
  and `note: <notice>` (`:181-190`).
- When the trimmed field is `content`, `markTruncatedAtLine`
  (`pkg/agent/agents/outcomes.go:266-279`) computes
  `truncatedAtLine = startLine + keptLines - 1` and appends
  ` Resume with startLine <truncatedAtLine+1>.` to the note (`:277`). `startLine`
  defaults to 1 when absent or unreadable (`:270-273`). The append is
  conditional: it happens only when `item["note"]` is already a non-empty string
  (`:275-278`), while `truncatedAtLine` is written unconditionally — an item can
  carry `truncatedAtLine` with no resume sentence.
- After the per-field pass, `boundItemAggregate`
  (`pkg/agent/agents/outcomes.go:224-260`) re-checks the joined fields as one
  string and may trim further fields; it overwrites `note` with that aggregate
  notice (`:252`), so an earlier per-field notice on the same item is lost.
- For flat results with no `results` array, the whole JSON encoding is checked
  (`pkg/agent/agents/outcomes.go:209-215`); a shortened map is re-decoded and
  gets `truncated`/`note`, and if the trimmed JSON no longer parses, the text is
  stored under `content` alongside the copy (`applyResultTrim`,
  `pkg/agent/agents/outcomes.go:305-321`).
- A note is written even when no guidance is configured (the guidance clause is
  optional in `pkg/agent/policy/guidance.go:90-92`).

**A second, non-policy writer of `truncated`/`truncatedAtLine`.** The read path
populates both fields from the environment's own line-range result before any
policy trimming runs (`readResultFromRange`,
`pkg/agent/tools/filesys/filesys.go:58-72`): `truncated` copies
`content.Truncated` and `truncatedAtLine` copies `content.EndLine` (`:65-70`).
That truncation carries no `note`, no `limit exceeded` notice, no guidance, and
no resume sentence; it is invisible to `CheckToolResult` and `trimToolResult`
(both only see the already-cut text). Two independent producers write the same
two fields on the same item — one with a notice, one with none.

The injected project context uses the same trimming function
(`pkg/agent/agents/context.go:84-86`); its extra note for files beyond the batch
cap is a plain sentence rather than a limit notice (§4.2).

---

## 4. Enforcement points: where each message is produced and where it lands

`pkg/agent/agents/cue.go:314-426` (`addCallbacks`) wires the four ADK callback
slots.

### 4.1 `BeforeAgent` — session admission

`pkg/agent/agents/cue.go:324-332`. Runs `CheckSession`. On any non-`Allow` verdict
the notice is returned as model-role content
(`genai.NewContentFromText(verdict.Notice, genai.RoleModel)`), and ADK ends the
invocation on a non-nil before-agent callback result
(`.extern/adk/agent/agent.go:304-321`). The event is authored by the agent and
carries the limit text as a model message. The `Stop` verdict's `Scope`/`Limit`
fields are not included anywhere; the model and the transcript see only the
sentence.

### 4.2 `BeforeModel` — project context injection

`pkg/agent/agents/context.go:24-144` (`injectProjectContext`). Not a limit check.
It selects instruction files touched by the latest tool result, caps them with
`BatchSize("fs_read", n)` (`:61`), reads them through
`filesys.ReadFilesForContext` (`context.go:72`), trims the response (`:84-86`),
and appends a synthetic call/response pair tagged with `InjectedContextKey` so accounting
excludes it (`:119`, `:131`).

When files are dropped by the batch cap the response map gets (`:81-82`):

- `droppedCount`: number not injected
- `note`: `<n> matching files were not injected: the fs_read maxBatchSize limit is <max>`

This note is a plain sentence in the `note` field, not a `limit exceeded (...)`
notice, and it carries no guidance sentence. It is the only place a
`maxBatchSize` outcome is reported without the standard notice format.

The injected path never runs `CheckBatch` either. `ReadFilesForContext` and
`ReadFiles` are the same function (`filesys.ReadFilesForContext`,
`pkg/agent/tools/filesys/filesys.go:230-238`, both delegating to `readFiles` at
`:240`), and `readFiles` calls `CheckBatch` nowhere — every `CheckBatch` call
site lives inside a tool handler closure (the seven listed in §3.4). The
injection batch is bounded only by the `BatchSize` slice at
`pkg/agent/agents/context.go:61-64`, and requests are handed to the read
function already cut to `maxBatch`. A `maxBatchSize` violation on this path can
therefore never surface as the `limit exceeded (maxBatchSize)` notice, per-item
or otherwise; the `droppedCount`/`note` pair above is the only report.

If the synthetic read's result is over an output cap, `trimToolResult` runs on
the same map. Because the map carries a `results` array, trimming adds
`truncated`/`note` per item and leaves the map-level `note` and `droppedCount` in
place, so one response can carry both the dropped-files note and item-level
trimming notes.

Errors from this stage are returned as Go errors out of the callback
(`pkg/agent/agents/context.go:76`, `:122`, `:134`):
`while encoding project context response: %w`,
`while appending project context call: %w`,
`while appending project context response: %w`. These abort the prompt rather
than reaching the model as a tool result. ADK yields a BeforeModel callback error
out of the model step (`.extern/adk/internal/llminternal/base_flow.go:469-480`),
which ends the run instead of continuing to the model call.

### 4.3 `BeforeTool` — batch and permission preflight

`pkg/agent/agents/cue.go:360-382`. Calls `CheckToolCall(tool, args, usage)`
(`pkg/agent/policy/limits.go:212-217`), which runs `CheckToolLimits` and then
`planBatch` (`pkg/agent/policy/permissions.go:397-441`).

**Non-`Allow` limit verdict.** The callback returns `verdictResult(v)`,
`pkg/agent/agents/outcomes.go:36-52`, a tool result map:

```text
status:     "limited"            ("denied" when scope == "permission")
limit:      <limit field name>
scope:      "session" | "turn" | "step" | "tools" | "permission"
tool:       <tool name, when present>
resource:   <resource, when present>
error:      <v.Notice — the limit notice or the denial message>
permission: "denied"             (only when scope == "permission")
```

The notice is carried in the `error` key even though nothing errored; the tool
never runs and no per-request detail is included.

**Permission outcomes from `planBatch`.** `planBatch` requires `args["requests"]`
to be a `[]any` of objects carrying a string in a field chosen by tool: `script`
for `exec`, `glob` for `fs_glob`, `path` otherwise
(`pkg/agent/policy/permissions.go:397-438`). Failure produces a `Deny` verdict
with a `DenialMessage` whose detail is `malformed batch arguments` and whose
resource is the literal `requests` or `requests[<i>]` / `requests[<i>].<field>`
(`pkg/agent/policy/permissions.go:384-393`).

| Plan outcome | Verdict | Message detail |
| --- | --- | --- |
| one element strictly denied | `Deny`, `Scope: permission` | `the entire batch was rejected before execution` (`pkg/agent/policy/permissions.go:426-429`) |
| every element filtered (`deny-filter`) | handled in the callback (`pkg/agent/agents/cue.go:372-376`) | per-item result maps, see below |
| some elements filtered | `Allow` with a plan | denied items are removed and recorded |

For an all-filtered batch, `BeforeTool` builds the result map itself via
`ApplyBatchPlan` (`pkg/agent/policy/permissions.go:443-489`): each denied item map
carries `permission: denied`, `status: denied`, `index`, and an `error` of
`DenialMessage(decision, "this request was filtered before execution")` (`:466-467`);
the top-level map gets `status: "filtered"`, `permission: "filtered"`,
`deniedCount`, and `allowedCount: 0` (`:473-474`).

For a partially filtered batch, allowed items are rewritten in place with
`permissionOriginalIndex`, and the first kept item carries
`permissionDeniedRequests`, `permissionAllowedCount`, `permissionDeniedCount`
(`pkg/agent/policy/permissions.go:479-487`). The denied items' text is merged in
by the AfterTool hook (§4.6).

**What the denial text omits.** `DenialMessage` receives only the `Decision` and a
fixed detail string (`pkg/agent/policy/permissions.go:297-303`), so several
causes collapse into the same wording:

- *Invalid shell syntax or a disabled feature.* `execCommands`
  (`pkg/agent/policy/shell.go:16-148`) returns a detailed error
  (`pkg/agent/policy/shell.go:19`: `invalid shell script: %w`; and the feature
  messages at `:40-141`: `heredocs are not allowed`,
  `input redirections are not allowed`, `output redirections are not allowed`,
  `pipelines are not allowed`, `AND/OR lists are not allowed`,
  `command substitution is not allowed`, `process substitution is not allowed`,
  `subshells and command groups are not allowed`, `control flow is not allowed`,
  `function declarations are not allowed`, `arithmetic expansion is not allowed`,
  `variable expansion is not allowed`, `shell evaluation is not allowed`,
  `background jobs are not allowed`, `command sequences are not allowed`), but
  `Authorize` discards the error and substitutes the pseudo-rule
  `<invalid shell script>` (`pkg/agent/policy/permissions.go:185-192`). The model
  reads e.g.
  `permission denied: exec resource "echo x | cat" matched deny-strict rule "<invalid shell script>"; the entire batch was rejected before execution; choose an allowed resource or ask the user to change the policy`
  and is never told which feature was disabled or where the parse failed.
- *Empty or NUL path.* `NormalizePath` returns `empty or malformed path`
  (`pkg/agent/policy/permissions.go:158-163`); the decision keeps only
  `<malformed resource>` (`:209-214`).
- *Unmatched resource under a governed tool.* The pseudo-rule `<unmatched>`
  (`pkg/agent/policy/permissions.go:91-94`) names no configured pattern, so the
  message does not say which patterns would have allowed the request.
- *Multi-command scripts.* `Authorize` decomposes a pipeline or AND/OR list into
  commands (`pkg/agent/policy/permissions.go:195-200`) and authorizes each; on
  denial `d.Resource` is reset to the full script while the rule is the one that
  matched a single decomposed command. The message quotes the whole script and
  the pattern, not the offending command.
- *Post-exec denials* (§4.5) are also rendered with `DenialMessage`, so they end
  in `choose an allowed resource or ask the user to change the policy` even
  though the changes have already been made and only publication was refused.

### 4.4 `AfterModel` — stopping, response trimming, call dropping

`pkg/agent/agents/cue.go:403-421`. Three operations in order:

1. `CheckModelResponse`; a `Stop` verdict becomes `terminalResponse(notice)`
   (`pkg/agent/agents/outcomes.go:55-57`) — a model-role content part with
   `TurnComplete: true`. Nothing in the response map identifies it as policy text
   other than the wording of the notice. A `Stop` also suppresses the model's own
   response text for that step (`pkg/agent/agents/cue.go:408-410`).
2. `trimResponseParts` (`pkg/agent/agents/outcomes.go:77-108`) bounds each text
   part with `LimitText` and inserts the notice as an additional model text part
   directly after the shortened part (`:94-96`). The notice in that position is
   `limit exceeded (maxOutputTokens): model step output kept <k> of <n> tokens. <step guidance>`.
3. `CheckParallelCalls`; on `Trim`, `trimResponseCalls`
   (`pkg/agent/agents/outcomes.go:111-136`) keeps the first `keep` function-call
   parts, drops the rest, and appends one text part with
   `pol.Notice("step", "maxToolCalls", "", "kept <keep> of <seen> tool calls, <dropped> dropped")`
   (`:129-131`). As noted in §3.3, the notice stored on the verdict is not the one
   delivered. Dropped calls are simply absent from the response; no per-call
   marker is added.

### 4.5 Tool handlers — filesystem and exec

Tool handlers return typed Go values, so their refusals appear either as a Go
error or as an item `status`/`error` pair inside the result. ADK converts a tool
error into a function response whose `error` text is the error's `Error()` string,
unless it is a recovered panic
(`.extern/adk/internal/toolinternal/tool.go:115-120`,
`.extern/adk/internal/llminternal/base_flow.go:1252-1260`).

**Batch cap.** Every `fs_*` and `exec` handler calls `pol.CheckBatch` on entry and
returns the notice as a Go error. On the normal path the callback has already
refused over-cap batches as `status: limited`, so this error is the
defense-in-depth surface; its text is identical to the callback's detail (§3.4)
but arrives as a plain error string without `status`/`limit`/`scope` fields.

**Missing environment (same three messages in both tool packages).**

- `while getting currEnv from state: <wrapped error>`
  (`pkg/agent/tools/filesys/filesys.go:217`, `pkg/agent/tools/exec/exec.go:67`)
- `no environment, attach a filesystem or container`
  (`pkg/agent/tools/filesys/filesys.go:220`, `pkg/agent/tools/exec/exec.go:70`)
- `state.currEnv is not a string`
  (`pkg/agent/tools/filesys/filesys.go:224`, `pkg/agent/tools/exec/exec.go:74`)

In `fs_read`, `fs_list`, `fs_glob`, `fs_grep` these become per-item
`status: "error"` with the message in `error`
(`pkg/agent/tools/filesys/filesys.go:246-247`, `:284-285`, `:334-335`,
`:382-383`). In the mutating tools (`fs_write`, `fs_edit`, `fs_del`) and `exec`
they are returned as Go errors (`pkg/agent/tools/filesys/filesys.go:432-434`,
`:464-466`, `:564-566`, `pkg/agent/tools/exec/exec.go:110-112`).

**Environment errors** from Dagger reads/writes/glob/grep are passed through
their own `Error()` text unchanged into the item `error` field
(`pkg/agent/tools/filesys/filesys.go:251-253`, `:289-291`, `:339-341`,
`:387-389`).

**`fs_list`, `fs_glob`, `fs_grep` discovered-path filtering.** After the resource
is fetched, the paths found are authorized individually.

| Situation | Item fields |
| --- | --- |
| strict denial on a discovered path | `status: denied`, `error: DenialMessage(decision, "directory results were withheld" / "glob results were withheld" / "grep results were withheld")` (`pkg/agent/tools/filesys/filesys.go:296-300`, `:350-354`, `:397-401`) |
| some paths filtered | result list filtered, `error: permission filtered <n> entries` / `permission filtered <n> matches` (`:311-313`, `:355-357`, `:413-415`), `status` stays `ok` |

So a filtered listing reports `status: "ok"` with a non-empty `error` containing
only a count — no paths, no rule, no `truncated` marker. The count is in a
sentence fragment without a period.

**`fs_glob` fixed cap.** More than 100 matches (`pkg/agent/tools/filesys/filesys.go:344`)
yields `status: "error"`, `error: too many results, narrow your glob pattern`
(`:345-347`). The 100 is hard-coded and not tied to any policy field, guidance, or
notice format.

**Handlers that receive no policy at all.** `FilesysMkdir`, `FilesysRename`, and
`FilesysCopy` (`pkg/agent/tools/filesys/filesys.go:490`, `:516`, `:537`) take no
`*policy.Policy` parameter: no `CheckBatch`, no `Authorize`, no
`fs_write`/`fs_edit`/`fs_del` governance, no output trim from their own side.
They do not have the three `currEnv` messages either — all three call
`getAndCheckCurrEnv`, but they route every failure, that one included, through
`filesysError` (`:209-212`) as an item-level `status: "error"`; `filesysError`
also writes `Filesys.ERROR: <path> <err>` to process stdout — the one message in
this subsystem that goes to the terminal rather than to the model. These three
are **not** registered by `buildTools`, which wires only read, list, glob, grep,
edit, write, del, and exec (`pkg/agent/agents/cue.go:271-294`); a tool name
outside that switch gets no policy wiring either. Terminal renderers for
`fs_mkdir`, `fs_rename`, and `fs_copy` do exist
(`pkg/agent/cmd/tui/components/messages/tool_component.go:37-39`), and none of
the three is a member of the governed set `filesystemTools`
(`pkg/agent/policy/permissions.go:16-20`), so the permission system has no
selector under which it could restrict them if they were ever attached.

**`exec` results and refusals.**

- Over-batch error as above (`pkg/agent/tools/exec/exec.go:106`).
- Timeout or cancellation: per-item statuses are `interrupted` (running items) or
  `not_run`, top-level `status: "interrupted"`, and
  `error: exec was interrupted: <context error>`
  (`pkg/agent/tools/exec/exec.go:50-63`, top-level string at `:62`; the filtered
  path sets the same text at `pkg/agent/tools/exec/filtered.go:36`). The candidate
  environment is not published.
- Unusual runner response: Go error
  `exec runner returned <n> results for one request`
  (`pkg/agent/tools/exec/filtered.go:63`).
- Runner error other than interruption: passed through as a Go error
  (`pkg/agent/tools/exec/exec.go:135-137`, `pkg/agent/tools/exec/filtered.go:58-60`).
- Changed-path denial (non-filtered policy, whole batch): every item is set to
  `status: denied` with **no** item-level error; top-level `status: denied` and
  `error: DenialMessage(denied[0], "batch filesystem changes were not published; offending paths: <path>, <path>, ...")`
  (`pkg/agent/tools/exec/exec.go:138-152`). The reported rule is the first denied
  path's decision, with its `Tool` rewritten to `exec`
  (`pkg/agent/policy/permissions.go:334-352`) — the message cannot say which of
  `fs_write`, `fs_edit`, or `fs_del` refused, and although scripts ran, their
  `stdout`/`stderr` are preserved on the items while their status says denied
  (`pkg/agent/tools/exec/exec.go:144-151`). `exitCode` is kept as the script's
  value.
- Changed-path denial with any filter rule in the policy (one-at-a-time
  execution, selected at `pkg/agent/tools/exec/exec.go:117-119`): the failing item
  gets `status: denied`, `error: DenialMessage(denied[0], "filesystem changes were not published; later scripts were not executed")`
  (`pkg/agent/tools/exec/filtered.go:69-70`); the top-level gets `status: denied`
  and `error: exec stopped at request <i>; last published environment is "<uri>"`
  (`:72-73`). The top-level error is a positional message with no permission
  wording; the permission wording lives only on the item. Later items remain
  `status: not_run` with empty `error` (`:25-28` initializes them so).

**`exec` user interruption** (from the runtime): unfinished calls are finalized
with a function response `{status: "interrupted", error: "Tool execution was
interrupted by the user"}` (`pkg/agent/runtime/prompt_execution.go:332`).

### 4.6 `AfterTool` — merging and trimming

`pkg/agent/agents/cue.go:386-402`. Two operations with policy meaning:

1. `MergeFilteredResults` (`pkg/agent/policy/permissions.go:505-558`) puts the
   filtered items back, restoring `index` from `permissionOriginalIndex`,
   insertion-sorting by index, and setting `permission: "filtered"`,
   `deniedCount`, `allowedCount` on the result map (`:556-557`). The per-item text
   from `ApplyBatchPlan`
   (`DenialMessage(decision, "this request was filtered before execution")`,
   `pkg/agent/policy/permissions.go:467`) is carried into the transcript and model
   context unchanged.
2. `trimToolResult` applies the `CheckToolResult` trim and appends the resume
   hint (§3.8).

If the tool returned a Go error the callback returns it unchanged
(`pkg/agent/agents/cue.go:388-390`): neither merging nor trimming runs, so an
error result is never bounded by the output cap.

### 4.7 Accounting boundary — no messages

`pkg/agent/services/session/session.go` owns `*policy.Account` (`:32`) and exposes
it through `Usage()` (`:38`). Accounting produces no user- or model-facing text of
its own. Two consequences matter for messages: usage seen by checks lags a
parallel burst (so a per-tool or turn cap refusal reports the count from
completed pairs, not including in-flight calls), and injected-context events
contribute nothing (`pkg/agent/policy/accounting.go`).

---

## 5. Configuration-time errors (not model-facing)

These abort agent construction; `pkg/agent/agents/cue.go:174` wraps them in
`while compiling policy for "<agent>": ...`. They reach the operator, not the
model.

| Origin | Message |
| --- | --- |
| `ValidateLimits` (`pkg/agent/config/policy.go:424-467`), tools defaults | `tools.maxOutputTokens must be -1 or greater` (`:418`), same form for `maxBatchSize` and `maxToolCalls` |
| `ValidateLimits`, scalar fields | `session.maxOutputTokens must be -1 or greater` and the same form for each session/turn/step field (`:406`) |
| `ValidateLimits`, tool selectors | `invalid tool limit selector "<name>"` (`:450`), `tools.<selector>.<field> must be -1 or greater` (`:462`) |
| `ValidateGuidance` (`pkg/agent/config/policy.go:469-476`) | `invalid tool guidance selector "<name>"` (`:472`) |
| `ValidateTrim` (`pkg/agent/config/policy.go:478-493`) | `trim.<scope>.first must be greater than zero` (`:489`) |
| `ToolLimitConfig.UnmarshalJSON` (`pkg/agent/config/policy.go:252-287`) | `tool limits: <err>` (`:255`), `tool limits: <field>: must be an integer: <err>` (`:263`, `:269`, `:275`, text from `:366`), `tool limit selector "<name>": <err>` (`:281`) |
| `ToolGuidanceConfig.UnmarshalJSON` (`pkg/agent/config/policy.go:306-341`) | `tool guidance: <err>` (`:309`), `tool guidance: <field>: must be a string: <err>` (`:317`, `:323`, `:329`, text from `:374`), `tool guidance selector "<name>": <err>` (`:335`) |
| `ToolPermissions.UnmarshalJSON` (`pkg/agent/config/types.go:120-136`) | `tool permissions: <err>` (`:128`) |
| `compilePermissions` (`pkg/agent/policy/permissions.go:105-156`) | `permission rule <i>: invalid tool selector "<name>"` (`:123`), `permission rule <j>: invalid effect "<effect>"` (`:133`), `permission rule <j>: invalid exec regexp: <err>` (`:139`), `permission rule <j>: invalid filesystem glob "<pattern>"` (`:145`), `permission rule <j>: invalid pattern` (`:149`) |
| `decodeAgentics` (`pkg/agent/runtime/backfill.go:114-115`) | `@agentic(limits|guidance|permissions) was moved under @agentic(policy), see .veg/policy.cue` (`:115`), `unknown @agentic("<kind>") kind` (`:117`) |
| `ConfigureTokenizer` (`pkg/agent/policy/tokenizer.go:30-57`) | `configure local tokenizer: <err>` (`:40`), `http tokenizer model "<m>" not found` (`:46`), `unknown tokenizer provider "<p>"` (`:54`) |

The `permission rule <n>` index is not stable or identifying: selector names are
sorted alphabetically before numbering (`pkg/agent/policy/permissions.go:108-112`),
and the effect/regexp/glob messages use the pattern's index within that
selector's list (`j`) while the selector message uses the selector's index (`i`),
so `permission rule 3` can refer to two different things. No message names the
selector for an effect/regexp/glob failure.

CUE schema constraints (`int & >=-1`, `first: int & >0`, the fixed selector
fields in `schemas/agentic/policy.cue`) reject other malformed policies before
the Go validation runs; those are CUE errors shown against the source location.

---

## 6. How each outcome reaches the model

| Outcome | Produced at | Carrier | Model sees |
| --- | --- | --- | --- |
| Session limit | `BeforeAgent` (`pkg/agent/agents/cue.go:326`) | model-role content, invocation ends | notice sentence as the assistant message |
| Session/turn limit | `AfterModel` (`pkg/agent/agents/cue.go:408`) | `terminalResponse` (`pkg/agent/agents/outcomes.go:55`), `TurnComplete` | notice sentence as the assistant message; the model's own text for that step is discarded |
| Step output trim | `AfterModel` (`pkg/agent/agents/cue.go:412`) | extra model text part (`pkg/agent/agents/outcomes.go:94` or `:95-96`) | notice sentence after each shortened part |
| Step call-count trim | `AfterModel` (`pkg/agent/agents/cue.go:417-418`) | dropped call parts + one text part (`pkg/agent/agents/outcomes.go:129-131`) | notice sentence; dropped calls absent |
| Tool/batch/call limit | `BeforeTool` (`pkg/agent/agents/cue.go:363-364`) | tool result map (`pkg/agent/agents/outcomes.go:36-52`) | `error: <notice>` with `status: limited`, `limit`, `scope`, `tool` |
| Permission denial (whole batch) | `BeforeTool` | tool result map | `error: <DenialMessage>` with `status: denied`, `permission: denied`, `tool`, `resource`, **no** `limit` |
| Filtered tool request | `BeforeTool` + `AfterTool` | merged item in `results` | item `error: <DenialMessage>`, `status: denied`, plus top-level `permission: filtered` and counts |
| Handler batch error | tool handler (`CheckBatch`) | Go error → `{"error": ...}` function response | notice text as an error string, no status/limit fields |
| Filesystem discovered-path denial/filter | `fs_list`/`fs_glob`/`fs_grep` | item fields | `DenialMessage` on strict denial; `permission filtered N entries/matches` on filter with `status: ok` |
| Exec changed-path refusal | `exec` (`pkg/agent/tools/exec/exec.go:138`) | result map | top-level `error: DenialMessage` carrying the offending paths, all items `status: denied` |
| Exec filtered refusal | `execFiltered` (`pkg/agent/tools/exec/filtered.go:67`) | result map | item `DenialMessage`, top-level positional `exec stopped at request N...`, later items `not_run` |
| Exec interrupted | `exec` / `execFiltered` | result map | `exec was interrupted: <ctx error>`, item statuses `interrupted`/`not_run` |
| Output trim | `AfterTool` (`pkg/agent/agents/cue.go:396`) | item `note` + `truncated: true` | notice text, with `Resume with startLine N.` appended for `content` |
| Injected-context batch cap | `BeforeModel` (`pkg/agent/agents/context.go:81-82`) | injected response map | `note` sentence + `droppedCount` |

Trimmed text itself is placed in the field, so the retained prefix is what the
model reads first and the notice (with guidance and, for file reads, the resume
line) follows inside the `note` field.

### 6.1 What the terminal user sees

The terminal UI renders a tool result from the same map fields the model reads,
so policy text reaches the operator unchanged.
`pkg/agent/cmd/tui/components/messages/tool_layout.go:149-160`
(`toolResultMarker`) picks the per-result ✓/✗ marker from `status` (anything
other than empty/`ok`/`success`), a non-zero `exitCode`, or a non-empty `error`;
it does not print the fields. The body text comes from each tool's
`ToolStatus` call (`pkg/agent/cmd/tui/components/messages/tool_format.go:93-103`),
which joins the non-empty `key` argument, `status`, and `error` strings into one
space-separated line; `tool_fs_read.go:19-21` uses that line and appends
` truncated` when `truncated` is true, and `tool_exec.go:21-23` appends `error`
under its stdout/stderr block. A tool component that exists (`fs_read`, `exec`,
etc.) renders its own subset, and any unknown tool falls back to `ToolJSON` of
the whole response (`tool_fallback.go:18`). The limit and denial notices
therefore appear in the transcript because they sit in `error`, without any
separate presentation: nothing distinguishes a policy notice from a tool
execution error in that view, and the `note` field on a trimmed item is not
rendered by these components. The only policy text that is intentionally
terminal-only is `filesysError`'s `Filesys.ERROR:` line (§4.5).

---

## 7. Current message-quality observations

Collected from the code above; listed for the record.

- **Observed values are inconsistently included.** `session reached its N step
  budget`, `session output exceeds N tokens`, `turn output exceeds N tokens`, and
  `session reached its N tool call/response pair budget` state only the cap
  (`pkg/agent/policy/limits.go:120`, `:169`, `:175`, `:178`, `:183`).
  `session already has N turns, max is M`, `invocation reached N steps, max is
  M`, and the tool call limits state both (`:117`, `:172`, `:243`, `:247`).
- **Which check fired is not always distinguishable.** The session `maxSteps`
  detail is byte-identical in `CheckSession` and `CheckModelResponse`
  (`pkg/agent/policy/limits.go:120` and `:169`).
- **Caps are unnamed in trim notices.** `CheckToolResult` says a result was kept
  to a token count but not which of `tools.maxOutputTokens` or the resolved
  `trim` prefix applied, nor what the configured value was
  (`pkg/agent/policy/limits.go:259-287`; the verdict carries only `Scope:
  "tools"`, `Limit: "maxOutputTokens"`). `LimitItemOutput` and `LimitText` use a
  third detail shape that omits `remaining` entirely
  (`pkg/agent/policy/limits.go:85`).
- **The step call-limit notice is rebuilt.** The policy package's own notice for
  `CheckParallelCalls`, including the `max is M` clause
  (`pkg/agent/policy/limits.go:204-205`), is discarded by the callback
  (`pkg/agent/agents/cue.go:417-418`) and replaced by
  `kept K of N tool calls, D dropped` (`pkg/agent/agents/outcomes.go:129-131`).
- **Disabled shell features and parse errors are erased.** The specific
  `execCommands` error (`pkg/agent/policy/shell.go:19` and `:40-141`) is not carried
  into any decision; the model sees only
  `matched deny-strict rule "<invalid shell script>"`
  (`pkg/agent/policy/permissions.go:185-192`). The same holds for an empty/NUL
  path (`<malformed resource>`, `:208-214`).
- **`<unmatched>` and `<malformed arguments>` are pseudo-rules.** They appear in
  the `matched ... rule "..."` slot (`pkg/agent/policy/permissions.go:91-94`,
  `:386`) even though no configured pattern exists, so the message implies a rule
  was consulted. The malformed-argument resource is the string `requests` or
  `requests[0].path` (`:408-423`), pointing at the schema field rather than at the
  invalid value.
- **Denial tool identity is lost on post-exec checks.** `AuthorizeExecPaths`
  overwrites `d.Tool` with `exec` (`pkg/agent/policy/permissions.go:344`), so the
  message shows `exec` matched a rule from `fs_write`, `fs_edit`, or `fs_del`
  without saying which one.
- **Fixed advice does not fit every denial.** `choose an allowed resource or ask
  the user to change the policy` (`pkg/agent/policy/permissions.go:302`) is
  appended to post-exec refusals (the change already happened; only publication
  was refused), to `<malformed arguments>`, and to `<invalid shell script>` where
  there is no allowed-resource choice to make.
- **Multi-command scripts quote the whole script.** The resource in the message is
  the full script; the matched pattern belongs to one decomposed command and that
  command is not named (`pkg/agent/policy/permissions.go:194-200`).
  <!-- I've definitely seen this one -->
- **Filtered listings report a count only, under `status: ok`.**
  `permission filtered <n> entries` / `permission filtered <n> matches`
  (`pkg/agent/tools/filesys/filesys.go:312`, `:356`, `:414`) carries no paths, no
  rule, no resource, and no period, and the item status stays `ok` while `error`
  is non-empty. Strict denial in the same three tools does set `status: denied`
  and does name a rule (`:297-298`, `:351-352`, `:398-399`).
- **`exec` batch denial marks every item denied with no item error.** The single
  top-level `error` enumerates offending paths, while script stdout/stderr and
  exit codes stay on the items (`pkg/agent/tools/exec/exec.go:144-151`). In the
  filtered path only the failing item has an error; later items are `not_run`
  with no reason (`pkg/agent/tools/exec/filtered.go:25-28`, `:68-74`).
- **Batch cap has two carriers.** Callback path: `status: limited` plus
  `limit: maxBatchSize` (`pkg/agent/agents/outcomes.go:37-41`). Handler path: a
  bare Go error string that is the notice (`pkg/agent/policy/limits.go:53-59`).
- **The context-injection cap has its own wording.**
  `<n> matching files were not injected: the fs_read maxBatchSize limit is <max>`
  sits in `note` with `droppedCount` (`pkg/agent/agents/context.go:81-82`), outside
  the `limit exceeded (...)` format and without guidance. `readFiles` is never
  given a `CheckBatch` call (`pkg/agent/tools/filesys/filesys.go:240`), so this
  hand-written sentence is the only report the path can produce; the notice form is
  unreachable there, not merely unused.
- **Two writers of `truncated`/`truncatedAtLine`, one of them silent.** The read
  path fills both fields from the environment's line-range result with no `note`,
  no notice, and no resume hint
  (`pkg/agent/tools/filesys/filesys.go:65-70`), while the policy trim fills the
  same two fields with a notice (§3.8). The resume sentence is additionally
  conditional on `note` being non-empty
  (`pkg/agent/agents/outcomes.go:275-278`), so `truncatedAtLine` can appear alone.
- **Three filesystem handlers accept no policy at all.** `FilesysMkdir`,
  `FilesysRename`, and `FilesysCopy` take no `*policy.Policy` and therefore have no
  batch, permission, or output messages of their own; they are not registered by
  `buildTools`, are absent from `filesystemTools`, and still have TUI renderers
  (§4.5).
- **`fs_glob`'s 100-result cap is a plain sentence** with no policy field, no
  notice prefix, and no configurable value
  (`pkg/agent/tools/filesys/filesys.go:344-347`).
- **Guidance is configuration only.** With no guidance configured, every limit
  notice ends at the detail period (`pkg/agent/policy/guidance.go:88-94`); the only
  built-in advice in the system is the fixed permission sentence
  (`pkg/agent/policy/permissions.go:302`).
- **Silent non-enforcement paths.** With no tokenizer or with a tokenizer that
  errors, output checks return the text unchanged
  (`pkg/agent/policy/limits.go:75-88`, `pkg/agent/policy/guidance.go:126-136`),
  `CountTokens` returns 0 (`pkg/agent/policy/limits.go:98-107`), and no message is
  produced for the degradation.
- **Permission, limit, and error text share the `error` key** in tool result
  maps, so the same field carries a limit notice, a denial message, and a Go error
  string depending on path (`pkg/agent/agents/outcomes.go:41`,
  `pkg/agent/policy/permissions.go:385-391`, `:467`); only
  `status`/`scope`/`permission` distinguish them, and those fields are absent on
  the handler-error path.
- **Guidance can come from the wrong scope.** Because `customGuidance`
  (`pkg/agent/policy/guidance.go:12-57`) consults the tools-scope defaults and
  selectors whenever the tool argument is non-empty, a step-scope `LimitText`
  notice (tool `model`, `pkg/agent/policy/limits.go:91-93`) and a turn-scope
  call denial (tool name, `:247`) can end in `guidance.tools.maxOutputTokens` or
  a tool selector's sentence when their own scope field is unset (§2.1). The
  sentence describes tool result sizes while the notice describes a model
  response part or a turn call cap.
- **The configured effect string can print `deny`.** `Decision.apply` copies the
  raw configured effect (`pkg/agent/policy/permissions.go:87`), so a policy written
  with `["**", "deny"]` produces `matched deny rule "**"` while a synthetic rule
  produces `matched deny-strict rule "<unmatched>"`; the same message vocabulary
  uses two different spellings for the same refusal class.

---

## 8. Existing test coverage of messages

Tests that assert on message text or wording (exact and substring):

| Test | Asserts |
| --- | --- |
| `pkg/agent/policy/permissions_test.go:438` `TestDenialMessage` | the denial message contains tool, resource, pattern, the supplied detail, and `change the policy` |
| `pkg/agent/policy/limits_test.go:76` `TestOutputPrefixAndMetadata` | the `kept <kept> of <original> tokens` substring in a `LimitItemOutput` notice |
| `pkg/agent/policy/limits_test.go:88` `TestPerToolGuidance` | selector-specific guidance replaces generic guidance in the notice |
| `pkg/agent/policy/limits_test.go:117` `TestCheckSessionUsesSuppliedUsage` | the `maxTurns` notice does not contain `startLine` |
| `pkg/agent/policy/limits_test.go:386` `TestZeroOutputTokensRetainsNothing` | a zero cap produces a notice |
| `pkg/agent/policy/limits_test.go:410` `TestStepGuidance` | step guidance text appears in a `LimitText` notice |
| `pkg/agent/agents/permissions_test.go:66` `TestBeforeToolCallbackReportsAllFilteredBatch` | all-filtered result item `error` contains `permission denied`; result map has `permission: filtered`, counts |
| `pkg/agent/agents/permissions_test.go:220` `TestTrimToolResultReportsRemainingTokens` | the trim note contains `tokens remaining` |
| `pkg/agent/agents/permissions_test.go:248` `TestTrimResponseCallsReportsDroppedCount` | the dropped-call notice contains `kept 1 of 3` |
| `pkg/agent/agents/trim_limits_test.go:32`, `:62`, `:75` | `truncatedAtLine` values and the `Resume with startLine` note suffix, including float `startLine` |
| `pkg/agent/agents/outcomes_test.go:137` `TestVerdictResultStatusVocabulary` | `status`/`permission`/`limit` keys on `verdictResult` |
| `pkg/agent/agents/outcomes_test.go:123` `TestApplyResultTrimShortensFlatResult` | `truncated`/`note` presence (note value is a fixture string) |
| `pkg/agent/agents/outcomes_test.go:196` `TestAfterModelCallbackTrimsOversizedResponsePart` | the notice part after a shortened part contains `maxOutputTokens` |
| `pkg/agent/agents/outcomes_test.go:148` `TestTrimResponseCallsKeepsOrderAndAddsNotice` | a non-call text part is added as the dropped-call notice |
| `pkg/agent/agents/trim_limits_test.go:169` `TestTrimResponseCallsKeepsAndReports` | the dropped-call notice contains `2 dropped` |
| `pkg/agent/agents/permissions_test.go:187` `TestAfterToolTrimSpecThroughCallback` | the trimmed item has `truncated: true` and a non-empty `note` |
| `pkg/agent/agents/permissions_test.go:271` `TestTrimToolResultBoundsItemAggregate` | the bounded item's combined field text is under the cap and the item has `truncated`/`note` |
| `pkg/agent/tools/exec/exec_test.go:98`, `:124`, `:167` | `not published` in error text, `status: denied`, `status: not_run`, and (at `:219`) `0 results` in the runner-error path |
| `pkg/agent/policy/scope_test.go:36` `TestExecFeaturesOnlyStillChecksShellFeatures` | the rule pattern is `<invalid shell script>` |
| `pkg/agent/policy/permissions_test.go:153`, `:181` | rule patterns `<malformed resource>` and `<unmatched>` |
| `pkg/agent/policy/permissions_test.go:229` `TestCheckToolCallMalformed` | the malformed-argument `Detail` contains `malformed` |
| `pkg/agent/policy/permissions_test.go:42` `TestCompileValidation` | compile errors contain one of `selector`, `effect`, `glob`, `regexp`, `invalid` |
| `pkg/agent/runtime/backfill_test.go:24` `TestDecodeAgenticsRejectsRetiredKinds` | the retired-kind error contains `policy` |
| `pkg/agent/runtime/prompt_execution_test.go:82` | the user-interruption function response error is `Tool execution was interrupted by the user` |

Tests that assert verdict kind, scope, limit, keep, remaining, or status but not
message text are the remainder of `pkg/agent/policy/limits_test.go`,
`pkg/agent/policy/precedence_test.go`, `pkg/agent/policy/shell_test.go`,
`pkg/agent/policy/accounting_test.go`,
`pkg/agent/policy/accounting_invariants_test.go`, `pkg/agent/policy/trim_test.go`,
`pkg/agent/config/policy_test.go`, `pkg/agent/config/policy_roundtrip_test.go`,
`pkg/agent/config/permissions_test.go`, and the `pkg/agent/agents` callback tests
(`outcomes_test.go`, `permissions_test.go`, `cue_test.go`, `context_test.go`).

Not covered by any assertion in the repository (searched across every `*_test.go`
outside `.extern/`; the only full-string assertions that exist are the ones in
the table above, all substrings):

- the literal prefix `limit exceeded (` — no test file contains it;
- the session and turn stop details (`session reached its ... step budget`,
  `session output exceeds ...`, `turn output exceeds ...`, `session reached its
  ... tool call/response pair budget`, `invocation reached ... steps`);
- the tool-call limit details (`... exceeds the N per-tool limit`, `... exceeds
  the N per-turn limit`). The phrase `per-tool limit` does appear in
  `pkg/agent/policy/limits_test.go:267`, but only in a `t.Fatalf` failure string
  that fires when the check itself fails to deny — not an assertion on message
  text;
- the `CheckParallelCalls` verdict detail (the delivered notice differs from it,
  so it is effectively untested text);
- the `<malformed arguments>` message body and its `requests[...]` resource
  (only the word `malformed` in `Detail` is checked);
- the `malformed resource` message body (only the pseudo-pattern is checked);
- the `<unmatched>` message body (only the pseudo-pattern is checked);
- the shell feature-denial message body (only the pseudo-pattern is checked); the
  shell tests assert on `execCommands`' own error being non-nil, not on its text;
- every handler-path message: the `CheckBatch` error text,
  `too many results, narrow your glob pattern`, the three `currEnv` messages,
  `exec was interrupted: ...`, `exec runner returned ...`,
  `exec stopped at request N; last published environment is ...`, and the
  `offending paths:` list;
- `permission filtered <n> entries` / `permission filtered <n> matches`;
- the injected-context `note` and `droppedCount`;
- the `LimitText` detail text (`model step output kept ...`); tests reach that
  notice only through a guidance substring (`TestStepGuidance`) or the
  `maxOutputTokens` substring (`TestAfterModelCallbackTrimsOversizedResponsePart`);
- full notice composition (any test that checks a complete `limit exceeded ...`
  string, with or without guidance and with the trailing period);
- the repository's actual `.veg/policy.cue` guidance strings, which are applied
  only at runtime and are not exercised by a test;
- configuration-time validation messages in their exact wording (limits tests
  assert only that an error is non-nil); the codec messages
  (`must be an integer`, `must be a string`) are also only asserted as non-nil;
  the `permission rule N:` prefix is checked only via the bare words `selector`,
  `effect`, `glob`, `regexp`, `invalid`.
- the tokenizer configuration messages (`unknown tokenizer provider`,
  `http tokenizer model ... not found`, `configure local tokenizer`) — no test
  asserts them.

There are no end-to-end or golden tests over policy messages, and no testscript
coverage anywhere outside `.extern/` (the repository tree does contain
`.extern/cue/` testscript fixtures, none of which cover policy messages). The
tests in `pkg/agent/agents` call the
callback adapters directly with hand-built args and results,
`pkg/agent/tools/exec/exec_test.go` drives tool handlers with a stub runner, and
`pkg/agent/tools/filesys/filesys_test.go` contains a single test
(`TestReadResultTruncatedAtLine`) covering `truncatedAtLine` only.

<!--
I do not think we need golden tests in this package.
It is supposed to be self contained, regular go tests ought to be sufficient.
-->

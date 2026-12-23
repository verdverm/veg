// CUE-driven test matrix for the agent policy package.
//
// The Go driver (cuetrix_test.go) loads `tests` from this file and runs each
// entry against the real policy. Cases are generated with CUE comprehensions:
// axes are values, and widening an axis adds cases without adding lines.
package testdata

import "list"

// --- expectation vocabulary -------------------------------------------------

// Verdict expectation: any field left unset is not asserted. kind defaults to
// allow so a passing case names only what makes it interesting.
#V: {
	kind:       *"allow" | "filter" | "deny" | "trim" | "stop"
	scope?:     string
	limit?:     string
	rule?:      string
	resource?:  string
	keep?:      int
	remaining?: int
	detailHas?: string
	noticeHas?: string
	noticeNo?:  string
}

// --- a single tool: batch-size cap swept over batch sizes -------------------

batchCaps: [{v: 0, n: "zero"}, {v: 1, n: "one"}, {v: -1, n: "unlimited"}]
batchNs:   [1, 2, 100]

batchTests: [for c in batchCaps for sz in batchNs {
	name: "batch_\(c.n)_n\(sz)"
	policy: limits: tools: maxBatchSize: c.v
	call: {op: "checkBatch", tool: "fs_read", n: sz}
	expect: #V & {
		if c.v >= 0 && sz > c.v {
			kind:      "deny"
			scope:     "tools"
			limit:     "maxBatchSize"
			detailHas: "fs_read received \(sz) requests, max is \(c.v)"
		}
	}
}]

// Guidance configured for a limit is appended to the notice.
batchGuidanceTests: [{
	name: "batch_guidance"
	policy: {
		limits: tools: maxBatchSize:   1
		guidance: tools: maxBatchSize: "batch fewer items"
	}
	call:   {op: "checkBatch", tool: "fs_read", n: 3}
	expect: {kind: "deny", scope: "tools", limit: "maxBatchSize", noticeHas: "batch fewer items"}
}]

// --- BatchSize: selector precedence ----------------------------------------

batchSizeTools: {
	fs_read:  2
	exec:     5
	fs_write: 5
}

batchSizeTests: [for t, want in batchSizeTools {
	name: "batchSize_\(t)"
	policy: limits: tools: {
		maxBatchSize: 100
		"*":          {maxBatchSize: 5}
		fs_read:      {maxBatchSize: 2}
	}
	call: {op: "batchSize", tool: t, n: 10}
	expect: batchSize: want
}]

// --- step scope: parallel tool calls in one response ----------------------

parallelNs: [1, 2, 4, 10]

parallelTests: [for cnt in parallelNs {
	name: "parallel_n\(cnt)"
	policy: limits: step: maxToolCalls: 2
	call: {op: "checkModelResponse", calls: cnt}
	expect: #V & {
		if cnt > 2 {
			kind:      "trim"
			scope:     "step"
			limit:     "maxToolCalls"
			keep:      2
			remaining: cnt - 2
			detailHas: "response requested \(cnt) tool calls, max is 2"
		}
	}
}]

// --- session scope: cumulative admission ----------------------------------

sessionLimits: {
	maxTurns: {
		cap:    1
		at:     {turns: 1}
		over:   {turns: 2}
		detail: "session already has 2 user/assistant turns, max is 1"
	}
	maxOutputTokens: {
		cap:    10
		at:     {outputTokens: 10}
		over:   {outputTokens: 11}
		detail: "session already used 11 output tokens, max is 10"
	}
}

sessionTests: [for lim, c in sessionLimits {
	name: "session_\(lim)_at_limit_ok"
	policy: limits: session: "\(lim)": c.cap
	call: {op: "checkSession", usage: session: c.at}
	expect: kind: "allow"
}, for lim, c in sessionLimits {
	name: "session_\(lim)_over_limit_stop"
	policy: limits: session: "\(lim)": c.cap
	call: {op: "checkSession", usage: session: c.over}
	expect: {
		kind:      "stop"
		scope:     "session"
		limit:     lim
		detailHas: c.detail
	}
}]

// --- model response: turn and session admission ---------------------------

responseCases: [
	{
		name: "turn_steps_ok"
		policy: limits: turn: maxSteps: 2
		call: {op: "checkModelResponse", text: "next", usage: turn: steps: 1}
		expect: kind: "allow"
	},
	{
		name: "turn_steps_stop"
		policy: limits: turn: maxSteps: 2
		call: {op: "checkModelResponse", text: "next", usage: turn: steps: 2}
		expect: {
			kind:      "stop"
			scope:     "turn"
			limit:     "maxSteps"
			detailHas: "turn invocation reached 3 steps, max is 2"
		}
	},
	{
		name: "provider_metadata_session_tokens_stop"
		policy: limits: session: maxOutputTokens: 10
		call: {
			op:               "checkModelResponse"
			text:             "next"
			candidatesTokens: 4
			thoughtTokens:    3
			usage: session: outputTokens: 4
		}
		expect: {
			kind:      "stop"
			scope:     "session"
			limit:     "maxOutputTokens"
			detailHas: "session output would reach 11 tokens, max is 10 (step added 7)"
		}
	},
	{
		name: "pending_calls_session_budget_stop"
		policy: limits: session: maxToolCalls: 5
		call: {op: "checkModelResponse", calls: 2, usage: session: calls: 4}
		expect: {
			kind:      "stop"
			scope:     "session"
			limit:     "maxToolCalls"
			detailHas: "session has 4 completed tool call/response pairs plus 2 pending, max is 5"
		}
	},
]

responseTests: [for c in responseCases {
	name:   "response_\(c.name)"
	policy: c.policy
	call:   c.call
	expect: c.expect
}]

// --- guidance: most-specific selector wins --------------------------------

guidanceTests: [{
	name: "guidance_exact_over_generic"
	policy: {
		limits: tools: maxOutputTokens: 2
		guidance: tools: {
			maxOutputTokens: "generic"
			exec:            {maxOutputTokens: "exec-specific"}
		}
	}
	call:   {op: "checkToolResult", tool: "exec", text: "one two three four five six seven eight"}
	expect: {kind: "trim", noticeHas: "exec-specific", noticeNo: "generic"}
}, {
	name: "guidance_default_applies"
	policy: {
		limits: tools: maxOutputTokens:   2
		guidance: tools: maxOutputTokens: "generic"
	}
	call:   {op: "checkToolResult", tool: "exec", text: "one two three four five six seven eight"}
	expect: {kind: "trim", noticeHas: "generic"}
}]

// --- trim: caps, trim.first, and no caps ----------------------------------

words: "one two three four five six seven eight nine ten"

trimTests: [{
	name: "trim_output_cap"
	policy: limits: tools: maxOutputTokens: 2
	call: {op: "checkToolResult", tool: "fs_read", text: words}
	expect: {
		kind:      "trim"
		scope:     "tools"
		limit:     "maxOutputTokens"
		detailHas: "fs_read tool result kept"
		noticeHas: "(maxOutputTokens=2)"
	}
}, {
	name: "trim_first_spec"
	policy: {
		limits: tools: maxOutputTokens: -1
		trim: tools: first:             1
	}
	call:   {op: "checkToolResult", tool: "fs_read", text: words}
	expect: {kind: "trim", scope: "tools", limit: "maxOutputTokens", noticeHas: "(trim.first=1)"}
}, {
	name: "trim_no_caps"
	policy: limits: tools: maxOutputTokens: -1
	call: {op: "checkToolResult", tool: "fs_read", text: words}
	expect: kind: "allow"
}]

// --- step-scope output bound ---------------------------------------------

limitTextTests: [{
	name:   "limit_text_unlimited"
	policy: {}
	call:   {op: "limitText", text: words}
	expect: kind: "allow"
}, {
	name: "limit_text_step_cap"
	policy: limits: step: maxOutputTokens: 2
	call:   {op: "limitText", text: words}
	expect: {kind: "trim", scope: "step", limit: "maxOutputTokens", noticeHas: "limit exceeded (maxOutputTokens): model step output kept"}
}]

// --- filesystem precedence: one pattern list swept over resources ---------

// Each entry is a pattern list plus the resources probed against it and what
// each probe expects. Comprehensions turn every combination into a case.
precedenceSweeps: [
	{
		name:     "allow_nested_deny_final"
		patterns: [["docs/**", "allow"], ["docs/images/**", "deny"], ["**", "deny"]]
		tool:     "fs_read"
		probes: {
			"docs/guide.md":          {kind: "allow", rule: "docs/**"}
			"docs/images/logo.svg":   {kind: "deny", rule: "docs/images/**"}
			"docs/images/deep/x.svg": {kind: "deny", rule: "docs/images/**"}
			"src/main.go":            {kind: "deny", rule: "**"}
		}
	},
	{
		name:     "directory_allow_overrides_broad_deny"
		patterns: [["docs/images/**", "deny"], ["docs/**", "allow"], ["**", "deny"]]
		tool:     "fs_read"
		probes: {
			"docs/images/logo.svg": {kind: "deny", rule: "docs/images/**"}
			"docs/readme.md":       {kind: "allow", rule: "docs/**"}
			"docs/assets/logo.svg": {kind: "allow", rule: "docs/**"}
			"src/main.go":          {kind: "deny", rule: "**"}
		}
	},
	{
		name:     "deeper_allow_overrides_broad_deny"
		patterns: [["**", "deny"], ["docs/**", "deny"], ["docs/public/**", "allow"]]
		tool:     "fs_read"
		probes: {
			"docs/public/index.md": {kind: "allow", rule: "docs/public/**"}
			"docs/private/key.txt": {kind: "deny", rule: "docs/**"}
			"src/main.go":          {kind: "deny", rule: "**"}
		}
	},
	{
		name:     "broad_allow_does_not_override_deeper"
		patterns: [["docs/public/**", "allow"], ["docs/**", "allow"]]
		tool:     "fs_read"
		probes: {
			"docs/public/index.md": {kind: "allow", rule: "docs/public/**"}
			"docs/guide.md":        {kind: "allow", rule: "docs/**"}
		}
	},
	{
		name:     "allow_does_not_override_deeper_filter"
		patterns: [["docs/**", "deny-filter"], ["**", "allow"]]
		tool:     "fs_read"
		probes: {
			"docs/private/key.txt": {kind: "filter", rule: "docs/**"}
			"src/main.go":          {kind: "allow", rule: "**"}
		}
	},
	{
		name:     "normalization"
		patterns: [["docs/images/**", "deny"], ["docs/**", "allow"], ["**", "deny"]]
		tool:     "fs_read"
		probes: {
			"docs/public/../images/logo.svg": {kind: "deny", rule: "docs/images/**", resource: "docs/images/logo.svg"}
		}
	},
	{
		name:     "normalization_cannot_escape_root"
		patterns: [["**", "allow"], ["/etc/**", "deny"]]
		tool:     "fs_read"
		probes: {
			"/work/../../etc/passwd": {kind: "deny", rule: "/etc/**", resource: "/etc/passwd"}
		}
	},
	{
		name:     "single_star_boundary"
		patterns: [["docs/*", "allow"], ["**", "deny"]]
		tool:     "fs_read"
		probes: {
			"docs/guide.md":        {kind: "allow", rule: "docs/*"}
			"docs/nested/guide.md": {kind: "deny", rule: "**"}
		}
	},
	{
		name:     "directory_name_is_not_recursive"
		patterns: [["**", "deny"], ["docs/", "allow"]]
		tool:     "fs_read"
		probes: {
			"docs/guide.md": {kind: "deny", rule: "**"}
		}
	},
	{
		name:     "dotfile_precedence"
		patterns: [["**/.env*", "deny"], ["**/.env.example", "allow"], ["**", "allow"]]
		tool:     "fs_read"
		probes: {
			"config/.env.example":    {kind: "deny", rule: "**/.env*"}
			"config/.env.production": {kind: "deny", rule: "**/.env*"}
		}
	},
	{
		name:     "other_tool_unrestricted"
		patterns: [["docs/**", "allow"], ["**", "deny"]]
		tool:     "fs_write"
		probes: {
			"docs/guide.md": {kind: "allow", rule: ""}
			"src/main.go":   {kind: "allow", rule: ""}
		}
	},
]

precedenceTests: [for s in precedenceSweeps for res, want in s.probes {
	name: "perm_\(s.name)_\(res)"
	policy: permissions: fs_read: patterns: s.patterns
	call:   {op: "authorize", tool: s.tool, resource: res}
	expect: want
}]

// --- tool selector precedence: tools x resources --------------------------

selectorPolicy: permissions: {
	"*":     {patterns: [["**", "allow"]]}
	"fs_*":  {patterns: [["docs/**", "allow"]]}
	fs_read: {patterns: [["docs/private/**", "deny-filter"]]}
	exec:    {patterns: [["^git status$", "allow"]]}
}

selectorResources: ["docs/new.md", "docs/private/key", "src/main.go"]

selectorExpect: {
	fs_write: {
		"docs/new.md":      {kind: "allow", rule: "docs/**"}
		"docs/private/key": {kind: "allow", rule: "docs/**"}
		"src/main.go":      {kind: "allow", rule: "**"}
	}
	fs_read: {
		"docs/new.md":      {kind: "allow", rule: "docs/**"}
		"docs/private/key": {kind: "filter", rule: "docs/private/**"}
		"src/main.go":      {kind: "allow", rule: "**"}
	}
	fs_del: {
		"docs/new.md":      {kind: "allow", rule: "docs/**"}
		"docs/private/key": {kind: "allow", rule: "docs/**"}
		"src/main.go":      {kind: "allow", rule: "**"}
	}
	exec: {
		"docs/new.md":      {kind: "deny", rule: "<unmatched>"}
		"docs/private/key": {kind: "deny", rule: "<unmatched>"}
		"src/main.go":      {kind: "deny", rule: "<unmatched>"}
	}
}

selectorTests: [for tl in ["fs_write", "fs_read", "fs_del", "exec"] for r in selectorResources {
	name:   "sel_\(tl)_\(r)"
	policy: selectorPolicy
	call:   {op: "authorize", tool: tl, resource: r}
	expect: selectorExpect[tl][r]
}]

// --- one selector must not restrict another tool --------------------------

leakTests: [{
	name: "leak_exec_patterns_only"
	policy: permissions: {
		exec:     {patterns: [["^go$", "allow"]]}
		fs_read:  {patterns: [["**", "deny"]]}
		fs_write: {}
	}
	call:   {op: "authorize", tool: "fs_write", resource: "anything"}
	expect: {kind: "allow", rule: ""}
}, {
	name: "leak_fs_read_denies"
	policy: permissions: {
		exec:     {patterns: [["^go$", "allow"]]}
		fs_read:  {patterns: [["**", "deny"]]}
		fs_write: {}
	}
	call:   {op: "authorize", tool: "fs_read", resource: "anything"}
	expect: {kind: "deny", rule: "**"}
}, {
	name: "leak_fs_list_unrestricted"
	policy: permissions: {
		exec:     {patterns: [["^go$", "allow"]]}
		fs_read:  {patterns: [["**", "deny"]]}
		fs_write: {}
	}
	call:   {op: "authorize", tool: "fs_list", resource: "anything"}
	expect: {kind: "allow", rule: ""}
}]

// --- exec shell features ---------------------------------------------------

shellTests: [{
	name: "exec_pipeline_disabled"
	policy: permissions: exec: features: allowPipelines: false
	call: {op: "authorize", tool: "exec", resource: "echo x | cat"}
	expect: {
		kind:      "deny"
		rule:      "<invalid shell script>"
		detailHas: "pipelines are not allowed"
	}
}, {
	name: "exec_plain_command_ok"
	policy: permissions: exec: features: allowPipelines: false
	call:   {op: "authorize", tool: "exec", resource: "echo x"}
	expect: {kind: "allow", rule: ""}
}]

// --- overlaps: usage-aware limits, plans, and check ordering --------------

overlapTests: [
	{
		name: "limit_zero_maxToolCalls_denies_with_usage"
		policy: limits: tools: maxToolCalls: 0
		call:   {op: "checkBatch", tool: "fs_read", n: 1}
		expect: {kind: "deny", scope: "tools", limit: "maxToolCalls", detailHas: "per-tool limit"}
	}, {
		name: "limit_maxToolCalls_allows_with_budget"
		policy: limits: tools: maxToolCalls: 2
		call: {op: "checkBatch", tool: "fs_read", n: 1, usage: turn: {toolCalls: fs_read: 1}}
		expect: kind: "allow"
	}, {
		name: "limit_maxToolCalls_denies_after_completed_calls"
		policy: limits: tools: maxToolCalls: 2
		call:   {op: "checkBatch", tool: "fs_read", n: 1, usage: turn: {toolCalls: fs_read: 2}}
		expect: {kind: "deny", scope: "tools", limit: "maxToolCalls"}
	}, {
		name: "limit_turn_maxToolCalls_denies_from_usage"
		policy: limits: turn: maxToolCalls: 3
		call:   {op: "checkBatch", tool: "exec", n: 1, usage: turn: calls: 3}
		expect: {kind: "deny", scope: "turn", limit: "maxToolCalls"}
	},
	{
		name: "limit_batch_beats_tool_and_turn_calls"
		policy: limits: {
			tools: {maxBatchSize: 1, maxToolCalls: 1}
			turn:  {maxToolCalls: 1}
		}
		call:   {op: "checkToolLimits", tool: "fs_read", n: 5, usage: turn: {calls: 4, toolCalls: fs_read: 4}}
		expect: {kind: "deny", scope: "tools", limit: "maxBatchSize"}
	}, {
		name: "limit_tool_calls_beats_turn_calls"
		policy: limits: {
			tools: maxToolCalls: 1
			turn: {maxToolCalls: 1}
		}
		call:   {op: "checkToolLimits", tool: "fs_read", n: 1, usage: turn: {calls: 4, toolCalls: fs_read: 2}}
		expect: {kind: "deny", scope: "tools", limit: "maxToolCalls", detailHas: "per-tool"}
	}, {
		name: "limit_turn_calls_fire_when_tool_under"
		policy: limits: {
			tools: maxToolCalls: 5
			turn: {maxToolCalls: 2}
		}
		call:   {op: "checkToolLimits", tool: "fs_read", n: 1, usage: turn: {calls: 2, toolCalls: fs_read: 1}}
		expect: {kind: "deny", scope: "turn", limit: "maxToolCalls"}
	},
	{
		name: "call_limit_beats_permission_deny"
		policy: {
			limits: tools: maxBatchSize: 1
			permissions: fs_read: {patterns: [["**", "allow"], ["secret/**", "deny"]]}
		}
		call:   {op: "checkToolCall", tool: "fs_read", resources: ["secret/a.md", "secret/b.md"]}
		expect: {kind: "deny", scope: "tools", limit: "maxBatchSize"}
	}, {
		name: "call_strict_batch_rejection"
		policy: permissions: fs_read: {patterns: [["**", "allow"], ["secret/**", "deny"]]}
		call: {op: "checkToolCall", tool: "fs_read", resources: ["docs/a.md", "secret/a.md"]}
		expect: {
			kind:      "deny"
			scope:     "permission"
			rule:      "secret/**"
			noticeHas: "the entire batch was rejected before execution"
		}
	}, {
		name: "call_partial_filter_keeps_rest"
		policy: permissions: fs_read: {patterns: [["**", "allow"], ["secret/**", "deny-filter"]]}
		call:   {op: "checkToolCall", tool: "fs_read", resources: ["docs/a.md", "secret/a.md"]}
		expect: {kind: "allow", keptCount: 1, deniedCount: 1}
	}, {
		name: "call_all_filter_keeps_none"
		policy: permissions: fs_read: {patterns: [["**", "allow"], ["secret/**", "deny-filter"]]}
		call:   {op: "checkToolCall", tool: "fs_read", resources: ["secret/a.md"]}
		expect: {kind: "allow", keptCount: 0, deniedCount: 1}
	}, {
		name: "call_malformed_item"
		policy: permissions: fs_read: {patterns: [["**", "allow"]]}
		call:   {op: "checkToolCall", tool: "fs_read", resources: ["docs/a.md"], argsKind: "badItem"}
		expect: {kind: "deny", scope: "permission", detailHas: "requests[0]"}
	},
	{
		name: "session_steps_stop_beats_parallel_trim"
		policy: limits: {
			session: maxSteps:  5
			step: maxToolCalls: 2
		}
		call:   {op: "checkModelResponse", calls: 4, usage: session: steps: 5}
		expect: {kind: "stop", scope: "session", limit: "maxSteps"}
	}, {
		name: "session_calls_stop_beats_parallel_trim"
		policy: limits: {
			session: maxToolCalls: 5
			step: maxToolCalls:    2
		}
		call:   {op: "checkModelResponse", calls: 4, usage: session: calls: 3}
		expect: {kind: "stop", scope: "session", limit: "maxToolCalls"}
	}, {
		name: "parallel_trim_fires_under_session_budget"
		policy: limits: {
			session: maxToolCalls: 10
			step: maxToolCalls:    2
		}
		call:   {op: "checkModelResponse", calls: 4, usage: session: calls: 3}
		expect: {kind: "trim", scope: "step", limit: "maxToolCalls", keep: 2, remaining: 2}
	},
	{
		name: "step_guidance_no_tool_guidance_leak"
		policy: {
			limits: step: maxOutputTokens:    2
			guidance: tools: maxOutputTokens: "TOOLS_ONLY_GUIDANCE"
		}
		call:   {op: "limitText", text: "one two three four five six seven eight"}
		expect: {kind: "trim", scope: "step", noticeHas: "model step output kept", noticeNo: "TOOLS_ONLY_GUIDANCE"}
	},
]

// --- the full matrix: one list, concatenated ----------------------------

allTestGroups: [batchTests, batchGuidanceTests, batchSizeTests, parallelTests, sessionTests, responseTests, guidanceTests, trimTests, limitTextTests, precedenceTests, selectorTests, leakTests, shellTests, overlapTests]

tests: list.Concat(allTestGroups)

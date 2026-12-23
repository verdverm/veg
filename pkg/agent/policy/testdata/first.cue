// CUE-driven test matrix for the agent policy package.
//
// The Go driver (cuetrix_test.go) loads the `tests` list from this file and
// runs every entry against the real policy structs. Sweeps are enumerated
// here in CUE: adding a value to an axis adds cases without touching Go.
//
// Each entry has:
//
//	name:    unique case name
//	policy:  the policy config (limits, permissions, guidance, trim)
//	call:    the check to run (op + inputs)
//	expect:  the expected verdict fields (empty means unchecked)
package testdata

import "list"

thePolicy: {
	// every case compiles through ResolvePolicy, like compileLimits in the
	// hand-written tests: defaults merged underneath the case's own policy
}

tests: list.Concat([batchTests, batchSizeTests, batchGuidanceTests, parallelTests, sessionTests, modelResponseTests, guidanceTests, trimTests, limitTextTests, precedenceTests, selectorTests, leakTests, shellTests, overlapTests])

// --- CheckBatch: cap vs unlimited swept over batch sizes -------------------

batchSizes: [{v: 1, name: "cap1"}, {v: -1, name: "unlimited"}]
batchN:     [1, 2, 100]

batchTests: [for m in batchSizes for b in batchN {
	name: "batch_\(m.name)_n\(b)"
	policy: limits: tools: maxBatchSize: m.v
	call: {
		op:   "checkBatch"
		tool: "fs_read"
		n:    b
	}
	expect: err: m.v == 1 && b > 1
	if m.v == 1 && b > 1 {
		expect: noticeHas: "limit exceeded (maxBatchSize): fs_read received \(b) requests, max is 1"
	}
}]

// CheckBatch reports guidance configured for the tool scope.
batchGuidanceTests: [{
	name: "batch_guidance"
	policy: {
		limits: tools: maxBatchSize:   1
		guidance: tools: maxBatchSize: "batch fewer items"
	}
	call: {
		op:   "checkBatch"
		tool: "fs_read"
		n:    3
	}
	expect: {
		err:       true
		noticeHas: "batch fewer items"
	}
}]

// --- BatchSize: selector precedence ---------------------------------------

batchSizeTests: [for t in ["fs_read", "exec", "fs_write"] {
	name: "batchSize_\(t)"
	policy: limits: tools: {
		maxBatchSize: 100
		"*":          {maxBatchSize: 5}
		fs_read:      {maxBatchSize: 2}
	}
	call: {
		op:   "batchSize"
		tool: t
		n:    10
	}
	expect: batchSize: {
		fs_read:  2
		exec:     5
		fs_write: 5
	}[t]
}]

// --- CheckParallelCalls: step-scope call count -----------------------------

parallelTests: [{
	name: "parallel_over"
	policy: limits: step: maxToolCalls: 2
	call: {
		op: "checkParallelCalls"
		n:  4
	}
	expect: {
		kind:      "trim"
		scope:     "step"
		limit:     "maxToolCalls"
		keep:      2
		remaining: 2
		detailHas: "response requested 4 tool calls, max is 2"
	}
}, {
	name: "parallel_at_limit"
	policy: limits: step: maxToolCalls: 2
	call: {
		op: "checkParallelCalls"
		n:  2
	}
	expect: kind: "allow"
}]

// --- CheckSession: invocation admission ------------------------------------

sessionTests: [{
	name: "session_first_turn_ok"
	policy: limits: session: maxTurns: 1
	call: {
		op: "checkSession"
		usage: session: turns: 1
	}
	expect: kind: "allow"
}, {
	name: "session_turn_budget_stop"
	policy: limits: session: maxTurns: 1
	call: {
		op: "checkSession"
		usage: session: turns: 2
	}
	expect: {
		kind:      "stop"
		scope:     "session"
		limit:     "maxTurns"
		detailHas: "session already has 2 user/assistant turns, max is 1"
		// a spent turn budget cannot be paged around
		noticeNo: "startLine"
	}
}, {
	name: "session_token_budget_stop"
	policy: limits: session: maxOutputTokens: 10
	call: {
		op: "checkSession"
		usage: session: outputTokens: 11
	}
	expect: {
		kind:      "stop"
		scope:     "session"
		limit:     "maxOutputTokens"
		detailHas: "session already used 11 output tokens, max is 10"
	}
}]

// --- CheckModelResponse: response admission --------------------------------

modelResponseTests: [{
	name: "turn_steps_ok"
	policy: limits: turn: maxSteps: 2
	call: {
		op:   "checkModelResponse"
		text: "next"
		usage: turn: steps: 1
	}
	expect: kind: "allow"
}, {
	name: "turn_steps_stop"
	policy: limits: turn: maxSteps: 2
	call: {
		op:   "checkModelResponse"
		text: "next"
		usage: turn: steps: 2
	}
	expect: {
		kind:      "stop"
		scope:     "turn"
		limit:     "maxSteps"
		detailHas: "turn invocation reached 3 steps, max is 2"
	}
}, {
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
}, {
	name: "pending_calls_session_budget_stop"
	policy: limits: session: maxToolCalls: 5
	call: {
		op:    "checkModelResponse"
		text:  "calls"
		calls: 2
		usage: session: calls: 4
	}
	expect: {
		kind:      "stop"
		scope:     "session"
		limit:     "maxToolCalls"
		detailHas: "session has 4 completed tool call/response pairs plus 2 pending, max is 5"
	}
}]

// --- Guidance: most-specific selector wins ---------------------------------

guidanceTests: [{
	name: "per_tool_guidance"
	policy: {
		limits: tools: maxOutputTokens: 2
		guidance: tools: {
			maxOutputTokens: "generic"
			exec:            {maxOutputTokens: "exec-specific"}
		}
	}
	call: {
		op:   "limitItemOutput"
		tool: "exec"
		text: "one two three four five six seven eight"
	}
	expect: {
		noticeHas: "exec-specific"
		noticeNo:  "generic"
	}
}, {
	name: "default_guidance"
	policy: {
		limits: tools: maxOutputTokens:   2
		guidance: tools: maxOutputTokens: "generic"
	}
	call: {
		op:   "limitItemOutput"
		tool: "exec"
		text: "one two three four five six seven eight"
	}
	expect: noticeHas: "generic"
}]

// --- Trim specs and CheckToolResult ----------------------------------------

trimTests: [{
	name: "tool_output_cap"
	policy: limits: tools: maxOutputTokens: 2
	call: {
		op:   "checkToolResult"
		tool: "fs_read"
		text: "one two three four five six seven eight nine ten"
	}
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
	call: {
		op:   "checkToolResult"
		tool: "fs_read"
		text: "one two three four five six seven eight nine ten"
	}
	expect: {
		kind:      "trim"
		noticeHas: "(trim.first=1)"
	}
}, {
	name: "no_caps"
	policy: limits: tools: maxOutputTokens: -1
	call: {
		op:   "checkToolResult"
		tool: "fs_read"
		text: "one two three four five six seven eight nine ten"
	}
	expect: kind: "allow"
}]

// --- LimitText: step-scope response-part bound -----------------------------

limitTextTests: [{
	name:   "limit_text_unlimited"
	policy: {}
	call: {
		op:   "limitText"
		text: "one two three four five six seven eight nine ten"
	}
	expect: {
		noticeHas: ""
		noticeNo:  "limit exceeded"
	}
}, {
	name: "limit_text_step_cap"
	policy: limits: step: maxOutputTokens: 2
	call: {
		op:   "limitText"
		text: "one two three four five six seven eight nine ten"
	}
	expect: {
		noticeHas: "limit exceeded (maxOutputTokens): model step output kept"
	}
}]

// --- Filesystem authorization: hand-checked precedence cases ---------------

precedenceCases: [
	{
		name:     "broad allow then nested deny then final deny"
		patterns: [["docs/**", "allow"], ["docs/images/**", "deny"], ["**", "deny"]]
		tool:     "fs_read"
		resource: "docs/guide.md"
		expect:   {kind: "allow", rule: "docs/**"}
	},
	{
		name:     "broad deny then directory allow then nested deny"
		patterns: [["docs/images/**", "deny"], ["docs/**", "allow"], ["**", "deny"]]
		tool:     "fs_read"
		resource: "docs/images/logo.svg"
		expect:   {kind: "deny", rule: "docs/images/**"}
	},
	{
		name:     "directory allow overrides broad deny"
		patterns: [["docs/images/**", "deny"], ["docs/**", "allow"], ["**", "deny"]]
		tool:     "fs_read"
		resource: "docs/readme.md"
		expect:   {kind: "allow", rule: "docs/**"}
	},
	{
		name:     "nested directory allow overrides broad deny"
		patterns: [["docs/images/**", "deny"], ["docs/**", "allow"], ["**", "deny"]]
		tool:     "fs_read"
		resource: "docs/assets/logo.svg"
		expect:   {kind: "allow", rule: "docs/**"}
	},
	{
		name:     "deeper allow overrides broad deny"
		patterns: [["**", "deny"], ["docs/**", "deny"], ["docs/public/**", "allow"]]
		tool:     "fs_read"
		resource: "docs/public/index.md"
		expect:   {kind: "allow", rule: "docs/public/**"}
	},
	{
		name:     "broad allow does not override deeper allow"
		patterns: [["docs/public/**", "allow"], ["docs/**", "allow"]]
		tool:     "fs_read"
		resource: "docs/public/index.md"
		expect:   {kind: "allow", rule: "docs/public/**"}
	},
	{
		name:     "deeper allow overrides broader deny"
		patterns: [["docs/public/**", "allow"], ["docs/**", "deny"]]
		tool:     "fs_read"
		resource: "docs/public/index.md"
		expect:   {kind: "allow", rule: "docs/public/**"}
	},
	{
		name:     "broad allow does not override deeper deny filter"
		patterns: [["docs/**", "deny-filter"], ["**", "allow"]]
		tool:     "fs_read"
		resource: "docs/private/key.txt"
		expect:   {kind: "filter", rule: "docs/**"}
	},
	{
		name:     "normalization reaches denied nested path"
		patterns: [["docs/images/**", "deny"], ["docs/**", "allow"], ["**", "deny"]]
		tool:     "fs_read"
		resource: "docs/public/../images/logo.svg"
		expect: {
			kind:     "deny"
			rule:     "docs/images/**"
			resource: "docs/images/logo.svg"
		}
	},
	{
		name:     "normalization cannot escape denied root"
		patterns: [["**", "allow"], ["/etc/**", "deny"]]
		tool:     "fs_read"
		resource: "/work/../../etc/passwd"
		expect: {
			kind:     "deny"
			rule:     "/etc/**"
			resource: "/etc/passwd"
		}
	},
	{
		name:     "single star does not cross directory boundary"
		patterns: [["docs/*", "allow"], ["**", "deny"]]
		tool:     "fs_read"
		resource: "docs/nested/guide.md"
		expect:   {kind: "deny", rule: "**"}
	},
	{
		name:     "deeper allow overrides broad deny two"
		patterns: [["**", "deny"], ["docs/**", "allow"]]
		tool:     "fs_read"
		resource: "docs/nested/guide.md"
		expect:   {kind: "allow", rule: "docs/**"}
	},
	{
		name:     "directory name is not a recursive glob"
		patterns: [["**", "deny"], ["docs/", "allow"]]
		tool:     "fs_read"
		resource: "docs/guide.md"
		expect:   {kind: "deny", rule: "**"}
	},
	{
		name:     "dotfile example remains denied by earlier broad deny"
		patterns: [["**/.env*", "deny"], ["**/.env.example", "allow"], ["**", "allow"]]
		tool:     "fs_read"
		resource: "config/.env.example"
		expect:   {kind: "deny", rule: "**/.env*"}
	},
	{
		name:     "nested dotfile remains denied"
		patterns: [["**/.env*", "deny"], ["**/.env.example", "allow"], ["**", "allow"]]
		tool:     "fs_read"
		resource: "config/.env.production"
		expect:   {kind: "deny", rule: "**/.env*"}
	},
	{
		// Only fs_read has patterns, so fs_write is unrestricted.
		name:     "rules for another tool do not restrict this tool"
		patterns: [["docs/**", "allow"], ["**", "deny"]]
		tool:     "fs_write"
		resource: "docs/guide.md"
		expect:   {kind: "allow", rule: ""}
	},
]

precedenceTests: [for c in precedenceCases {
	name: "perm_\(c.name)"
	policy: permissions: fs_read: patterns: c.patterns
	call: {
		op:       "authorize"
		tool:     c.tool
		resource: c.resource
	}
	expect: c.expect
}]

// --- Selector precedence swept over tools x resources ----------------------

selectorPolicy: permissions: {
	"*":     {patterns: [["**", "allow"]]}
	"fs_*":  {patterns: [["docs/**", "allow"]]}
	fs_read: {patterns: [["docs/private/**", "deny-filter"]]}
	exec:    {patterns: [["^git status$", "allow"]]}
}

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

selectorTests: [for t in ["fs_write", "fs_read", "fs_del", "exec"] for r in ["docs/new.md", "docs/private/key", "src/main.go"] {
	name:   "sel_\(t)_\(r)"
	policy: selectorPolicy
	call: {
		op:       "authorize"
		tool:     t
		resource: r
	}
	expect: selectorExpect[t][r]
}]

// --- One selector must not restrict another tool ---------------------------

leakTests: [{
	name: "leak_exec_patterns_only"
	policy: permissions: {
		exec:     {patterns: [["^go$", "allow"]]}
		fs_read:  {patterns: [["**", "deny"]]}
		fs_write: {}
	}
	call: {
		op:       "authorize"
		tool:     "fs_write"
		resource: "anything"
	}
	expect: {kind: "allow", rule: ""}
}, {
	name: "leak_fs_read_denies"
	policy: permissions: {
		exec:     {patterns: [["^go$", "allow"]]}
		fs_read:  {patterns: [["**", "deny"]]}
		fs_write: {}
	}
	call: {
		op:       "authorize"
		tool:     "fs_read"
		resource: "anything"
	}
	expect: {kind: "deny", rule: "**"}
}, {
	name: "leak_fs_list_unrestricted"
	policy: permissions: {
		exec:     {patterns: [["^go$", "allow"]]}
		fs_read:  {patterns: [["**", "deny"]]}
		fs_write: {}
	}
	call: {
		op:       "authorize"
		tool:     "fs_list"
		resource: "anything"
	}
	expect: {kind: "allow", rule: ""}
}]

// --- Exec shell features ----------------------------------------------------

shellTests: [{
	name: "exec_pipeline_disabled"
	policy: permissions: exec: features: allowPipelines: false
	call: {
		op:       "authorize"
		tool:     "exec"
		resource: "echo x | cat"
	}
	expect: {
		kind:      "deny"
		rule:      "<invalid shell script>"
		detailHas: "pipelines are not allowed"
	}
}, {
	name: "exec_plain_command_ok"
	policy: permissions: exec: features: allowPipelines: false
	call: {op: "authorize", tool: "exec", resource: "echo x"}
	expect: {kind: "allow", rule: ""}
}]

// --- Overlap, usage-aware batch/tool checks, and batch plans ---------------

overlapTests: [
	{
		name: "checkBatch_zero_maxToolCalls_denies_with_usage"
		policy: limits: tools: maxToolCalls: 0
		call: {op: "checkBatch", tool: "fs_read", n: 1}
		expect: {err: true, kind: "deny", scope: "tools", limit: "maxToolCalls", detailHas: "per-tool limit"}
	}, {
		name: "checkBatch_maxToolCalls_allows_with_budget"
		policy: limits: tools: maxToolCalls: 2
		call: {op: "checkBatch", tool: "fs_read", n: 1, usage: turn: {toolCalls: fs_read: 1}}
		expect: {kind: "allow"}
	}, {
		name: "checkBatch_maxToolCalls_denies_after_completed_calls"
		policy: limits: tools: maxToolCalls: 2
		call: {op: "checkBatch", tool: "fs_read", n: 1, usage: turn: {toolCalls: fs_read: 2}}
		expect: {err: true, kind: "deny", scope: "tools", limit: "maxToolCalls"}
	}, {
		name: "checkBatch_turn_maxToolCalls_denies_from_usage"
		policy: limits: turn: maxToolCalls: 3
		call: {op: "checkBatch", tool: "exec", n: 1, usage: turn: {calls: 3}}
		expect: {err: true, kind: "deny", scope: "turn", limit: "maxToolCalls"}
	},
	{
		name: "tool_limits_batch_beats_tool_and_turn_calls"
		policy: limits: {
			tools: {maxBatchSize: 1, maxToolCalls: 1}
			turn:  {maxToolCalls: 1}
		}
		call: {op: "checkToolLimits", tool: "fs_read", n: 5, usage: turn: {calls: 4, toolCalls: fs_read: 4}}
		expect: {kind: "deny", scope: "tools", limit: "maxBatchSize"}
	}, {
		name: "tool_limits_tool_calls_beats_turn_calls"
		policy: limits: {
			tools: maxToolCalls: 1
			turn:  {maxToolCalls: 1}
		}
		call: {op: "checkToolLimits", tool: "fs_read", n: 1, usage: turn: {calls: 4, toolCalls: fs_read: 2}}
		expect: {kind: "deny", scope: "tools", limit: "maxToolCalls", detailHas: "per-tool"}
	}, {
		name: "tool_limits_turn_calls_fire_when_tool_under"
		policy: limits: {
			tools: maxToolCalls: 5
			turn:  {maxToolCalls: 2}
		}
		call: {op: "checkToolLimits", tool: "fs_read", n: 1, usage: turn: {calls: 2, toolCalls: fs_read: 1}}
		expect: {kind: "deny", scope: "turn", limit: "maxToolCalls"}
	},
	{
		name: "tool_call_limit_beats_permission_deny"
		policy: {
			limits: tools: maxBatchSize: 1
			permissions: fs_read: {patterns: [["**", "allow"], ["secret/**", "deny"]]}
		}
		call: {op: "checkToolCall", tool: "fs_read", resources: ["secret/a.md", "secret/b.md"]}
		expect: {kind: "deny", scope: "tools", limit: "maxBatchSize"}
	}, {
		name: "tool_call_strict_batch_rejection"
		policy: permissions: fs_read: {patterns: [["**", "allow"], ["secret/**", "deny"]]}
		call: {op: "checkToolCall", tool: "fs_read", resources: ["docs/a.md", "secret/a.md"]}
		expect: {
			kind: "deny", scope: "permission", rule: "secret/**"
			noticeHas: "the entire batch was rejected before execution"
		}
	}, {
		name: "tool_call_partial_filter_keeps_rest"
		policy: permissions: fs_read: {patterns: [["**", "allow"], ["secret/**", "deny-filter"]]}
		call: {op: "checkToolCall", tool: "fs_read", resources: ["docs/a.md", "secret/a.md"]}
		expect: {kind: "allow", keptCount: 1, deniedCount: 1}
	}, {
		name: "tool_call_all_filter_keeps_none"
		policy: permissions: fs_read: {patterns: [["**", "allow"], ["secret/**", "deny-filter"]]}
		call: {op: "checkToolCall", tool: "fs_read", resources: ["secret/a.md"]}
		expect: {kind: "allow", keptCount: 0, deniedCount: 1}
	}, {
		name: "tool_call_malformed_item"
		policy: permissions: fs_read: {patterns: [["**", "allow"]]}
		call: {op: "checkToolCall", tool: "fs_read", resources: ["docs/a.md"], argsKind: "badItem"}
		expect: {kind: "deny", scope: "permission", detailHas: "requests[0]"}
	},
	{
		name: "session_steps_stop_beats_parallel_trim"
		policy: limits: {
			session: maxSteps: 5
			step: maxToolCalls: 2
		}
		call: {op: "checkModelResponse", calls: 4, usage: session: {steps: 5}}
		expect: {kind: "stop", scope: "session", limit: "maxSteps"}
	}, {
		name: "session_calls_stop_beats_parallel_trim"
		policy: limits: {
			session: maxToolCalls: 5
			step: maxToolCalls: 2
		}
		call: {op: "checkModelResponse", calls: 4, usage: session: {calls: 3}}
		expect: {kind: "stop", scope: "session", limit: "maxToolCalls"}
	}, {
		name: "parallel_trim_fires_under_session_budget"
		policy: limits: {
			session: maxToolCalls: 10
			step: maxToolCalls: 2
		}
		call: {op: "checkModelResponse", calls: 4, usage: session: {calls: 3}}
		expect: {kind: "trim", scope: "step", limit: "maxToolCalls", keep: 2, remaining: 2}
	},
	{
		name: "step_guidance_no_tool_guidance_leak"
		policy: {
			limits: step: maxOutputTokens: 2
			guidance: tools: maxOutputTokens: "TOOLS_ONLY_GUIDANCE"
		}
		call: {op: "limitText", text: "one two three four five six seven eight"}
		expect: {kind: "trim", scope: "step", noticeHas: "model step output kept", noticeNo: "TOOLS_ONLY_GUIDANCE"}
	},
]


// Overlaps: usage-aware limits, plans, and check ordering.
package testdata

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

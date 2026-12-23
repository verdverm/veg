// CheckModelResponse: parallel tool calls and turn/session admission.
package testdata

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

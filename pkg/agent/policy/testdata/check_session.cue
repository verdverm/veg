// CheckSession: cumulative admission against session budgets.
package testdata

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

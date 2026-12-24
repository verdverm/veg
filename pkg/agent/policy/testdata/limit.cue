// Step-scope output bound (limitText).
package testdata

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

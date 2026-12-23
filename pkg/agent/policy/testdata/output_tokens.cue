// OutputTokens, CheckToolResult and TrimSpec: output caps and guidance.
package testdata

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

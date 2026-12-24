// Trim: caps, trim.first, and no caps.
package testdata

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

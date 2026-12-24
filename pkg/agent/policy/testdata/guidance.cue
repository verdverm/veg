// Guidance: most-specific selector wins.
package testdata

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

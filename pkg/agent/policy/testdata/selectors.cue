// Tool selector precedence: tools x resources.
package testdata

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

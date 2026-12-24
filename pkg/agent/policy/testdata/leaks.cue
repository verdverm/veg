// Leaks: one selector must not restrict another tool.
package testdata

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

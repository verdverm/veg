// Authorize: filesystem precedence and tool selector precedence.
package testdata

// --- filesystem precedence: one pattern list swept over resources ---------

// Each entry is a pattern list plus the resources probed against it and what
// each probe expects. Comprehensions turn every combination into a case.
precedenceSweeps: [
	{
		name:     "allow_nested_deny_final"
		patterns: [["docs/**", "allow"], ["docs/images/**", "deny"], ["**", "deny"]]
		tool:     "fs_read"
		probes: {
			"docs/guide.md":          {kind: "allow", rule: "docs/**"}
			"docs/images/logo.svg":   {kind: "deny", rule: "docs/images/**"}
			"docs/images/deep/x.svg": {kind: "deny", rule: "docs/images/**"}
			"src/main.go":            {kind: "deny", rule: "**"}
		}
	},
	{
		name:     "directory_allow_overrides_broad_deny"
		patterns: [["docs/images/**", "deny"], ["docs/**", "allow"], ["**", "deny"]]
		tool:     "fs_read"
		probes: {
			"docs/images/logo.svg": {kind: "deny", rule: "docs/images/**"}
			"docs/readme.md":       {kind: "allow", rule: "docs/**"}
			"docs/assets/logo.svg": {kind: "allow", rule: "docs/**"}
			"src/main.go":          {kind: "deny", rule: "**"}
		}
	},
	{
		name:     "deeper_allow_overrides_broad_deny"
		patterns: [["**", "deny"], ["docs/**", "deny"], ["docs/public/**", "allow"]]
		tool:     "fs_read"
		probes: {
			"docs/public/index.md": {kind: "allow", rule: "docs/public/**"}
			"docs/private/key.txt": {kind: "deny", rule: "docs/**"}
			"src/main.go":          {kind: "deny", rule: "**"}
		}
	},
	{
		name:     "broad_allow_does_not_override_deeper"
		patterns: [["docs/public/**", "allow"], ["docs/**", "allow"]]
		tool:     "fs_read"
		probes: {
			"docs/public/index.md": {kind: "allow", rule: "docs/public/**"}
			"docs/guide.md":        {kind: "allow", rule: "docs/**"}
		}
	},
	{
		name:     "allow_does_not_override_deeper_filter"
		patterns: [["docs/**", "deny-filter"], ["**", "allow"]]
		tool:     "fs_read"
		probes: {
			"docs/private/key.txt": {kind: "filter", rule: "docs/**"}
			"src/main.go":          {kind: "allow", rule: "**"}
		}
	},
	{
		name:     "normalization"
		patterns: [["docs/images/**", "deny"], ["docs/**", "allow"], ["**", "deny"]]
		tool:     "fs_read"
		probes: {
			"docs/public/../images/logo.svg": {kind: "deny", rule: "docs/images/**", resource: "docs/images/logo.svg"}
		}
	},
	{
		name:     "normalization_cannot_escape_root"
		patterns: [["**", "allow"], ["/etc/**", "deny"]]
		tool:     "fs_read"
		probes: {
			"/work/../../etc/passwd": {kind: "deny", rule: "/etc/**", resource: "/etc/passwd"}
		}
	},
	{
		name:     "single_star_boundary"
		patterns: [["docs/*", "allow"], ["**", "deny"]]
		tool:     "fs_read"
		probes: {
			"docs/guide.md":        {kind: "allow", rule: "docs/*"}
			"docs/nested/guide.md": {kind: "deny", rule: "**"}
		}
	},
	{
		name:     "directory_name_is_not_recursive"
		patterns: [["**", "deny"], ["docs/", "allow"]]
		tool:     "fs_read"
		probes: {
			"docs/guide.md": {kind: "deny", rule: "**"}
		}
	},
	{
		name:     "dotfile_precedence"
		patterns: [["**/.env*", "deny"], ["**/.env.example", "allow"], ["**", "allow"]]
		tool:     "fs_read"
		probes: {
			"config/.env.example":    {kind: "deny", rule: "**/.env*"}
			"config/.env.production": {kind: "deny", rule: "**/.env*"}
		}
	},
	{
		name:     "other_tool_unrestricted"
		patterns: [["docs/**", "allow"], ["**", "deny"]]
		tool:     "fs_write"
		probes: {
			"docs/guide.md": {kind: "allow", rule: ""}
			"src/main.go":   {kind: "allow", rule: ""}
		}
	},
]

precedenceTests: [for s in precedenceSweeps for res, want in s.probes {
	name: "perm_\(s.name)_\(res)"
	policy: permissions: fs_read: patterns: s.patterns
	call:   {op: "authorize", tool: s.tool, resource: res}
	expect: want
}]

// --- tool selector precedence: tools x resources --------------------------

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

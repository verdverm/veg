package agentic

import (
	"github.com/verdverm/veg/schemas"
	// "github.com/verdverm/veg/schemas/common"
)

// Chat represents a call to an LLM via the `veg chat with' command.
// You can put these in your module to provide ChatGPT like interactions
// for the other components in your module, or make a module just for Chats.
Agent: {
	schemas.Veg // needed for reFerences

	#veg: agentic: {root: true, kind: "agent"}

	// name: common.NameLabel
	name: string

	// default model
	model?: string

	// description for man and machine
	description?: string

	// Ordered prompt template files concatenated for the initial system prompt.
	promptFiles: [...string]

	tools:     [...string]
	toolsets:  [...string]
	mcp:       [...string]
	subagents: [...string]

	// Replaces the project defaults when present, including with an empty map.
	// Use agentic.#ExecPermissions when configuring exec.
	permissions?: #Permissions | #ExecPermissions

	// name of an agentic environment
	environ?: string

}

#PermissionEffect: "allow" | "deny" | "deny-strict" | "deny-filter"

#Permissions: {
	[string]~(tool,_): {
		patterns: [...#PermissionPattern]
		...
	}
}

// exec-only permission extension
#ExecPermissions: #Permissions & {
	exec: {
		features?:             #ShellFeatures
		enforceFSPermissions?: bool
	}
}

#ShellFeatures: {
	// Value used for feature flags omitted from this configuration.
	allowDefault: bool | *true
	// Permit << and <<- inline document input.
	allowHeredocs: bool | *allowDefault
	// Permit $(...) and legacy backtick command substitution.
	allowCommandSubstitution: bool | *allowDefault
	// Permit <(...) and >(...) process substitution.
	allowProcessSubstitution: bool | *allowDefault
	// Permit parenthesized subshells and brace command groups.
	allowSubshells: bool | *allowDefault
	// Permit if, for, while, and case statements.
	allowControlFlow: bool | *allowDefault
	// Permit shell function declarations.
	allowFunctions: bool | *allowDefault
	// Permit commands ending in &.
	allowBackground: bool | *allowDefault
	// Permit | and |& command pipelines.
	allowPipelines: bool | *allowDefault
	// Permit && and || conditional command lists.
	allowAndOr: bool | *allowDefault
	// Permit multiple commands separated by semicolons or newlines.
	allowSequences: bool | *allowDefault
	// Permit $((...)) arithmetic expansion.
	allowArithmetic: bool | *allowDefault
	// Convenience flag permitting both input and output redirection.
	allowRedirections: bool | *allowDefault
	// Permit < and <> input redirection independently.
	allowInputRedirects: bool | *allowDefault
	// Permit >, >>, and related output redirection independently.
	allowOutputRedirects: bool | *allowDefault
	// Permit $VAR and ${...} parameter expansion.
	allowExpansions: bool | *allowDefault
	// Permit eval, exec, source, and . commands.
	allowEvaluation: bool | *allowDefault
}

#PermissionPattern: {
	pattern: string
	effect:  #PermissionEffect
}

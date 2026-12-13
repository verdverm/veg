package agentic

import (
	"github.com/verdverm/veg/schemas"
	"github.com/verdverm/veg/schemas/common"
)

// Chat represents a call to an LLM via the `veg chat with' command.
// You can put these in your module to provide ChatGPT like interactions
// for the other components in your module, or make a module just for Chats.
Agent: {
	schemas.#veg // needed for reFerences

	#veg: agentic: {root: true, kind: "agent"}

	name: common.NameLabel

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
	permissions?: #Permissions

	// name of an agentic environment
	environ?: string

}

#PermissionEffect: "allow" | "deny" | "deny-strict" | "deny-filter"

#Permissions: {
	[string]~(tool,_): {
		patterns: [...#PermissionPattern]
		features?: #ShellFeatures
	}
}

#ShellFeatures: {
	allowHeredocs?:            bool
	allowCommandSubstitution?: bool
	allowProcessSubstitution?: bool
	allowSubshells?:           bool
	allowControlFlow?:         bool
	allowFunctions?:           bool
	allowBackground?:          bool
	allowArithmetic?:          bool
	allowRedirections?:        bool
	allowExpansions?:          bool
	allowEvaluation?:          bool
}

#PermissionPattern: {
	pattern: string
	effect:  #PermissionEffect
}

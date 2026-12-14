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
	permissions?: #Permissions

	// Replaces the project defaults when present, including with an empty map.
	limits?: #Limits

	guidance?: #Guidance

	// name of an agentic environment
	environ?: string

}

#SessionLimits: {
	maxOutputTokens?: int & >=-1
	maxBatchSize?:    int & >=-1
	maxToolCalls?:    int & >=-1
	maxSteps?:        int & >=-1
	maxTurns?:        int & >=-1 // upper limit on session user/assistant pairs
}

#TurnLimits: {
	maxOutputTokens?: int & >=-1
	maxBatchSize?:    int & >=-1
	maxToolCalls?:    int & >=-1
	maxSteps?:        int & >=-1 // message part, thinking part, or tool call/response pair
}

#UnitLimits: {
	// -1 means no limit
	maxOutputTokens?: int & >=-1
	maxBatchSize?:    int & >=-1
	maxToolCalls?:    int & >=-1 // call/resp pairs (counted as one)
}

#Limits: {
	session: {
		// max session limits
		limits: #SessionLimits

		// per-turn limits
		turn: #TurnLimits

		// per-event limits (message,thinking,toolcall)
		event: #UnitLimits
	}

	// tool limits
	tools: {
		// per-tool limits (default/fallback/set-all)
		limits: #UnitLimits

		"*"?:      #ToolLimitRule
		"fs_*"?:   #ToolLimitRule
		fs_ro?:    #ToolLimitRule
		fs_rw?:    #ToolLimitRule
		fs_read?:  #ToolLimitRule
		fs_list?:  #ToolLimitRule
		fs_glob?:  #ToolLimitRule
		fs_grep?:  #ToolLimitRule
		fs_write?: #ToolLimitRule
		fs_edit?:  #ToolLimitRule
		fs_del?:   #ToolLimitRule
		exec?:     #ToolLimitRule
	}
}

#ToolLimitRule: {
	// per-tool limits (by matching patterns like permissions)
	limits: #UnitLimits
}

#UnitGuidance: {
	maxOutputTokens?: string
	maxBatchSize?:    string
	maxToolCalls?:    string
}

#SessionGuidance: {
	maxOutputTokens?: string
	maxBatchSize?:    string
	maxToolCalls?:    string
	maxTurns?:        string
	maxSteps?:        string
}

#TurnGuidance: {
	maxOutputTokens?: string
	maxBatchSize?:    string
	maxToolCalls?:    string
	maxSteps?:        string
}

#Guidance: {
	session: {
		limits: #SessionGuidance
		turn:   #TurnGuidance
		event:  #UnitGuidance
	}
	tools: {
		guidance:  #UnitGuidance
		"*"?:      #ToolGuidanceRule
		"fs_*"?:   #ToolGuidanceRule
		fs_ro?:    #ToolGuidanceRule
		fs_rw?:    #ToolGuidanceRule
		fs_read?:  #ToolGuidanceRule
		fs_list?:  #ToolGuidanceRule
		fs_glob?:  #ToolGuidanceRule
		fs_grep?:  #ToolGuidanceRule
		fs_write?: #ToolGuidanceRule
		fs_edit?:  #ToolGuidanceRule
		fs_del?:   #ToolGuidanceRule
		exec?:     #ToolGuidanceRule
	}
}

#ToolGuidanceRule: {
	guidance: #UnitGuidance
}

#PermissionEffect: "allow" | "deny" | "deny-strict" | "deny-filter"

#Permissions: {
	[string]~(tool,_): {
		patterns: [...[string, #PermissionEffect]]
	}

	// exec-only permission extension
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

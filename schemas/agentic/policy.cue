package agentic

// Policy definitions. The project-level `policy?` and the per-agent
// `Agent.policy?` fields live in agent.cue and reference #Policy from here.
// The runtime-wide `tokenizer` block stays top-level in tokenizer.cue, not
// under policy (it is not per agent).

#Policy: {
	// parallelToolCalls runs tool calls requested in one model response
	// concurrently when true. Concurrent execution causes race conditions
	// for dependent calls (e.g. editing a file and running tests in the same
	// batch); false runs them sequentially in the order the model called them.
	parallelToolCalls: bool | *false
	limits:            #Limits
	permissions:       #Permissions
	guidance:          #Guidance
	trim:              #Trim
}

// --- limits: per-scope caps; -1 = unlimited, omitted = default ------------

#Limits: {
	// session, turn, step, tools - biggest scope to smallest

	session: {
		maxOutputTokens?: int & >=-1
		maxToolCalls?:    int & >=-1 // call/response pairs, counted as one
		maxSteps?:        int & >=-1 // model round trips in the whole session
		maxTurns?:        int & >=-1 // user/assistant pairs
	}

	turn: {
		maxOutputTokens?: int & >=-1
		maxToolCalls?:    int & >=-1
		maxSteps?:        int & >=-1 // model round trips in one invocation
	}

	step: {
		// one model round trip (replaces the old `event` scope)
		maxOutputTokens?: int & >=-1 // max size of one response part
		maxToolCalls?:    int & >=-1 // tool calls one response may request (parallel calls)
	}

	tools: {
		// per tool call / batch element. maxBatchSize is tool-scope only: it
		// bounds one tool call's request list, so it has no session or turn
		// counterpart.
		maxOutputTokens?: int & >=-1
		maxBatchSize?:    int & >=-1
		maxToolCalls?:    int & >=-1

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
	// per-tool limits (by matching selectors like permissions)
	maxOutputTokens?: int & >=-1
	maxBatchSize?:    int & >=-1
	maxToolCalls?:    int & >=-1
}

// --- guidance: same scope tree, free-text per limit ------------------------

#Guidance: {
	session: {
		maxOutputTokens?: string
		maxToolCalls?:    string
		maxSteps?:        string
		maxTurns?:        string
	}
	turn: {
		maxOutputTokens?: string
		maxToolCalls?:    string
		maxSteps?:        string
	}
	step: {
		maxOutputTokens?: string
		maxToolCalls?:    string
	}
	tools: {
		maxOutputTokens?: string
		maxBatchSize?:    string
		maxToolCalls?:    string
		"*"?:             #ToolGuidanceRule
		"fs_*"?:          #ToolGuidanceRule
		fs_ro?:           #ToolGuidanceRule
		fs_rw?:           #ToolGuidanceRule
		fs_read?:         #ToolGuidanceRule
		fs_list?:         #ToolGuidanceRule
		fs_glob?:         #ToolGuidanceRule
		fs_grep?:         #ToolGuidanceRule
		fs_write?:        #ToolGuidanceRule
		fs_edit?:         #ToolGuidanceRule
		fs_del?:          #ToolGuidanceRule
		exec?:            #ToolGuidanceRule
	}
}

#ToolGuidanceRule: {
	maxOutputTokens?: string
	maxBatchSize?:    string
	maxToolCalls?:    string
}

// --- trim: how to cut when a limit is hit; inherits upward to session ------

#TrimSpec: {
	first: int & >0 // keep the first N tokens of the result
}

#Trim: {
	// optional at every scope; a scope without a trim spec uses the level
	// above it, ending at session
	session?: #TrimSpec
	turn?:    #TrimSpec
	step?:    #TrimSpec
	tools?:   #TrimSpec
}

// --- permissions: unchanged selector/pattern tree (incl. exec extension) ---

#PermissionEffect: "allow" | "deny" | "deny-strict" | "deny-filter"

#Permissions: {
	[string]~(tool,_): {
		patterns: [...[string, #PermissionEffect]]
	}

	// exec-only permission extension
	exec: {
		features?:            #ShellFeatures
		enforceFSPermissions: bool | *true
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

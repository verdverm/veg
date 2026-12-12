package config

// Tool output limits for the coding agents. These layer over the built-in
// defaults in pkg/agent/config.DefaultToolLimits; a negative value disables
// that limit.
//
// The @agentic tag lets the agentic-node loader pick this up as well as the
// whole-package decode.
limits: {
	@agentic(limits)

	// tool calls allowed in one invocation; the excess are dropped
	maxToolCalls: 10

	// requests allowed in one call to any batch tool (fs_*, exec)
	maxBatchRequests: 10

	// output of a single request, unless overridden in outputLimits
	maxOutputBytes: 42000

	// total model tokens allowed in one invocation; -1 means no limit
	maxTokensPerTurn: 100000

	outputLimits: {
		fs_read: 120000
		exec:    120000
	}

}

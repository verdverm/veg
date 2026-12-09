package config

// Tool output limits for the coding agents. These layer over the built-in
// defaults in pkg/agent/config.DefaultToolLimits; a negative value disables
// that limit. Agents may override any of these under agents.<name>.limits.
//
// The @agentic tag lets the agentic-node loader pick this up as well as the
// whole-package decode.
limits: {
	@agentic(limits)

	// tool calls allowed in a single model message; the excess are dropped
	maxToolCalls: 10

	// requests allowed in one call to any batch tool (fs_*, exec)
	maxBatchRequests: 10

	// output of a single request, unless overridden in outputLimits
	maxOutputBytes: 42000

	// total tool output allowed in one invocation before results are withheld
	maxTurnOutputBytes: 250000

	// whole-file reads (no startLine/endLine) allowed in one invocation
	maxReadsPerTurn: 10

	outputLimits: {
		fs_read: 120000
		exec:    120000
	}

	// guidance appended to every limit-exceeded notice. Leave unset to use the
	// built-in message telling the agent to reply with a more targeted request.
	// guidance: "be more targeted"
}

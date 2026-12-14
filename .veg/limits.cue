package config

// Tool output and session work limits. Zero explicitly disables a limit;
// omission inherits defaults. Agent-level limits replace this project policy.
limits: {
	@agentic(limits)
	session: {
		limits: {}
		turn: {
			maxSteps:        100
			maxOutputTokens: 125000
		}
		event: {
			maxToolCalls: 10
		}
	}
	tools: {
		limits: {
			maxOutputTokens: 25000
			maxBatchSize:    10
		}
		fs_read: limits: maxOutputTokens: 5000
		exec: limits: maxOutputTokens:    5000
	}
	// guidance: "be more targeted"
}

// One tokenizer for all agents and models. "http" may be selected with
// tokenizer.http.model naming a configured model whose endpoint/auth is used.
tokenizer: {
	@agentic(tokenizer)
	provider: "local"
	local: encoding: "o200k_base"
}

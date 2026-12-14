package config

import "github.com/verdverm/veg/schemas/agentic"

// Tool output and session work limits. -1 explicitly disables a limit;
// omission inherits defaults. Agent-level limits replace this project policy.
limits: agentic.#Limits & {
	@agentic(limits)
	session: {
		limits: {}
		turn: {
			maxSteps:        200
			maxOutputTokens: 200000
		}
		event: {
			maxToolCalls: 10
		}
	}
	tools: {
		limits: {
			maxOutputTokens: 5000
			maxBatchSize:    10
		}
		fs_read: limits: maxOutputTokens: 10000
		exec: limits: maxOutputTokens:    10000
	}
	// Exact per-tool/per-limit guidance can be added under guidance below.
}

guidance: agentic.#Guidance & {
	@agentic(guidance)
	session: {
		limits: {}
		turn:   {}
		event:  {}
	}
	tools: guidance: {}
}

// One tokenizer for all agents and models. "http" may be selected with
// tokenizer.http.model naming a configured model whose endpoint/auth is used.
tokenizer: agentic.#Tokenizer & {
	@agentic(tokenizer)
	provider: "local"
	local: encoding: "o200k_base"
}

package config

import "github.com/verdverm/veg/schemas/agentic"

// Project policy: per-scope limits, permissions, guidance, and trim.
// -1 explicitly disables a limit; omission inherits defaults.
// An agent-level policy replaces this project policy entirely.
policy: agentic.#Policy & {
	@agentic(policy)

	limits: {
		session: {}
		turn: {
			maxSteps:        200
			maxOutputTokens: 200000
		}
		step: {
			maxToolCalls: 10
		}
		tools: {
			maxOutputTokens: 5000
			maxBatchSize:    10
			fs_read: maxOutputTokens: 10000
			exec:    maxOutputTokens: 10000
		}
	}

	// How to cut an over-limit result. Inherits upward to session.
	trim: session: {
		unit:  "lines"
		first: 200
	}

	guidance: {
		session: {}
		turn:    {}
		step:    {}
		tools:   {}
	}

	permissions: {
		fs_rw: {
			patterns: [
				["**", "allow"]
				[".git/**", "deny"]
				[".extern/**", "deny"]
			]	
		}
		exec: {
			patterns: [
				// deny dedicated tool workarounds commonly used
				["^awk ", "deny"]
				["^cat ", "deny"]
				["^sed ", "deny"]
				["^python3 .* -c (\"|')", "deny"]

				// generally allow things
				[".*", "allow"]
			]
			features: {
				// deny common clanker shenanigans
				allowHeredocs: false
				allowEvaluation: false
				allowBackground: false
				allowSubshells: false
				allowOutputRedirects: false
				allowCommandSubstitution: false
				allowProcessSubstitution: false
			}
		}
	}
}

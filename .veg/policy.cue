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
			exec: maxOutputTokens:    10000
		}
	}

	// How many tokens to keep when an over-limit result is cut. Inherits
	// upward to session.
	trim: session: {
		first: 4000
	}

	// Free-text suffix appended to a limit notice, per scope and limit.
	guidance: {
		session: {
			maxTurns:        "The session turn budget is spent; finish with what you have and tell the user what remains."
			maxSteps:        "The session step budget is spent; finish with what you have and tell the user what remains."
			maxOutputTokens: "The session output budget is spent; finish with what you have and tell the user what remains."
			maxToolCalls:    "The session tool call budget is spent; finish with what you have and tell the user what remains."
		}
		turn: {
			maxSteps:        "This turn reached its step budget; summarize and stop."
			maxOutputTokens: "This turn reached its output budget; summarize and stop."
			maxToolCalls:    "This turn reached its tool call budget; summarize and stop."
		}
		step: {
			maxOutputTokens: "Reply with a shorter message: one focused step of reasoning or a small answer."
			maxToolCalls:    "Request fewer tool calls in one response; batch fewer items or do the rest next step."
		}
		tools: {
			maxOutputTokens: "Reply with a more targeted request: narrow glob/grep patterns, name specific paths, batch at most maxBatchSize items, and read line ranges (startLine/endLine) instead of whole files."
			maxBatchSize:    "Reply with a more targeted request: narrow glob/grep patterns, name specific paths, batch at most maxBatchSize items, and read line ranges (startLine/endLine) instead of whole files."
			maxToolCalls:    "That tool has used its call budget for this turn; use another tool or finish up."
		}
	}

	permissions: {
		"fs_*": {
			patterns: [
				// project dir
				["**", "allow"] // relative
				["/work/**", "allow"] // absolute
				[".extern/**", "deny"]
				["extensions/**", "deny"]

				// everything else outside or with an absolute path
				["/tmp/**", "deny"]
				// probably need to wory about go path here?
			]
		}
		// fs_rw: {
		// 	patterns: [
		// 		// project dir
		// 		["**", "allow"] // relative
		// 		["/work/**", "allow"] // absolute
		// 		[".extern/**", "deny"]
		// 		["extensions/**", "deny"]

		// 		// everything else outside or with an absolute path
		// 		["/tmp/**", "deny"]
		// 		// probably need to wory about go path here?
		// 	]
		// }
		exec: {
			patterns: [

				// deny dedicated tool workarounds commonly used
				["^sh ", "deny"]
				["^awk ", "deny"]
				["^cat ", "deny"]
				["^nl ", "deny"]
				["^ln ", "deny"]
				["^sed ", "deny"]
				["^perl ", "deny"]
				["^python ", "deny"]
				["^python3 ", "deny"]
				["^node ", "deny"]
				// deny inline evaluation used to bypass dedicated tools and shell permissions
				// ["^python3 .* -c [\"']", "deny"]
				// ["^node .* ?(-e|--eval)(=| )", "deny"]

				// generally allow things
				[".*", "allow"]
			]
			features: {
				// deny common clanker shenanigans
				allowHeredocs:            false
				allowEvaluation:          false
				allowBackground:          false
				allowSubshells:           false
				allowOutputRedirects:     false
				allowCommandSubstitution: false
				allowProcessSubstitution: false
			}
		}
	}
}

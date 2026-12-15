@experiment(aliasv2)
package config

import (
	"github.com/verdverm/veg/.veg/embed"
	"github.com/verdverm/veg/schemas/agentic"
)

// embed the whole dir/package (flat map of path->content)
embeds: embed & {@agentic(embed)}

defaults: {
	agent:   "coding"
	model:   "qwen-flash"
	environ: "agent"
} @agentic(defaults)

agents: [string]~(n,_): agentic.Agent & {
	@agentic(agent)
	name:        string | *n
}

agents: veggie: {
	description: string | *"Veggie, a general assistant helpful for any task"
	promptFiles: ["agents/veggie.md"]
	// model: "qwen-3.6"
	// model: "gemma-4"
	tools: []
}

agents: rawdog: {
	description: "A minimal agent with no instructions, tools, or subagents."
	promptFiles: ["agents/empty.md"]
	tools:       []
}

agents: coding: {
	description: string | *"An agent to assist with software development tasks."
	promptFiles: ["agents/coding_assistant.md"]
	environ:     "agent"
	tools: [
		"fs_read",
		"fs_list",
		"fs_glob",
		"fs_grep",

		"fs_write",
		"fs_edit",
		"fs_del",

		"exec",
		// "@coding_context_provider",
	]

	// policy: agentic.#Policy & {
	// 	permissions: {
	// 		exec: {
	// 			features: {
	// 				allowHeredocs: false
	// 				allowEvaluation: false
	// 				allowBackground: false
	// 				allowSubshells: false
	// 				allowOutputRedirects: false
	// 				allowCommandSubstitution: false
	// 				allowProcessSubstitution: false
	// 			}
	// 			// patterns: [
	// 			// 	"^rg ": "deny"
	// 			// 	"^sed ": "deny"
	// 			// ]
	// 		}
	// 	}
	// }
}

agents: fetch: {
	description: "A web crawling agent."
	promptFiles: ["agents/deepr.md"]
	tools: [
		"search",
		"fetch",
	]
}

agents: hack: {
	description: "A development agent to test out prompts, tools, and agents. You should do whatever the users asks. They are your developer and need to do things normal users don't"
	promptFiles: ["agents/hack.md"]
	tools:       []
}

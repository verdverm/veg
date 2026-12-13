@experiment(aliasv2)
package config

import (
	"github.com/verdverm/veg/.veg/embed"
)

// embed the whole dir/package (flat map of path->content)
embeds: embed & {@agentic(embed)}

defaults: {
	agent:   "coding"
	model:   "qwen4-35b"
	environ: "agent"
} @agentic(defaults)

agents: [string]~(n,_): {
	@agentic(agent)

	name:        string | *n
	model:       string | *"qwen-flash"
	description: string
	promptFiles: [...string]
	// globalInstruction: string
	tools:     [...string]
	toolsets:  [...{name: string, tools: [...string]}]
	mcp:       [...string]
	subagents: [...string]
	// Replaces the project defaults when present, including with an empty map.
	permissions?: {
		[string]~(_tool,_): {
			patterns: [...{
				pattern: string
				effect:  "allow" | "deny" | "deny-strict" | "deny-filter"
			}]
			features?: {
				allowDefault: bool | *false
				allowHeredocs:            bool | *allowDefault
				allowCommandSubstitution: bool | *allowDefault
				allowProcessSubstitution: bool | *allowDefault
				allowSubshells:           bool | *allowDefault
				allowControlFlow:         bool | *allowDefault
				allowFunctions:           bool | *allowDefault
				allowBackground:          bool | *allowDefault
				allowPipelines:           bool | *allowDefault
				allowAndOr:               bool | *allowDefault
				allowSequences:           bool | *allowDefault
				allowArithmetic:          bool | *allowDefault
				allowRedirections:        bool | *allowDefault
				allowInputRedirects:      bool | *allowDefault
				allowOutputRedirects:     bool | *allowDefault
				allowExpansions:          bool | *allowDefault
				allowEvaluation:          bool | *allowDefault
			}
		}
	}

	// name of an environ
	environ?: string
}

agents: veggie: {
	description: string | *"Veggie, a general assistant helpful for any task"
	promptFiles: ["agents/veggie.md"]
	// model: "qwen-3.6"
	// model: "gemma-4"
	tools: []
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
}

agents: coding_assist: {
	description: string | *"Veggie Code, a sophisticated assistant for senior developers."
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
}

agents: agents_md_gen: {
	description: string | *"Agent to explore and generate AGENTS.md files."
	promptFiles: ["agents/agents_md_gen.md"]
	tools: [
		"fs_read",
		"fs_list",
		"fs_glob",
		"fs_grep",

		"fs_write",
		"fs_edit",
		"fs_del",
	]
}

agents: rawdog: {
	description: "A minimal agent with no instructions, tools, or subagents."
	promptFiles: ["agents/empty.md"]
	tools:       []
}

// agents: coding_assist_ro: {
//   description: string | *"Veggie Code, a sophisticated assistant for senior developers."
//   instruction: string | *"agents/coding_assro.md"
//   environment: "golang:1.25-trixie"
//   tools: [
//     "cache_put",
//     "cache_del",

//     "fs_read",
//     "fs_list",
//     "fs_glob",
//     "fs_grep",

//     // "exec",
//     // "@coding_context_provider",
//   ]
// }

// agents: coding_context_provider: {
//   description: string | *"Returns the relevant context from directory listings, file contents, and/or terminal history necessary to aid completing a task based on the query"
//   instruction: string | *"agents/coding_context_provider.md"
//   tools: [
//     "cache_put",
//     "cache_del",
//     "fs_read",
//     "fs_list",
//     "fs_grep",
//   ]
// }

// agents: deepc: {
//   description: "A deep research agent specializing in code base analysis to iteratively search, evaluate, summarize, and build well cited research."
//   instruction: "agents/deepr.md"
//   tools: [
//     "cache_put",
//     "cache_del",
//     "fs_read",
//     "fs_list",
//     "fs_grep",
//     "fs_write",
//     "search",
//     "fetch",
//   ]
// }

// agents: deepr: {
//   description: "A deep research agent to iteratively search, evaluate, summarize, and build well cited reports."
//   instruction: "agents/deepr.md"
//   tools: [
//     "cache_put",
//     "cache_del",
//     "fs_read",
//     "fs_list",
//     "fs_grep",
//     "fs_write",
//     "search",
//     "fetch",
//   ]
// }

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
	// mcp: [
	//   "quickbooks",
	// ]
}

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

	// Replaces the project policy entirely when present, including its
	// permissions and guidance. An agent that sets only limits also drops the
	// project's permissions. Unset inherits the project policy.
	policy?: #Policy

	// name of an agentic environment
	environ?: string

}

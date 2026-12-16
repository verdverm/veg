package config

import "github.com/verdverm/veg/schemas/agentic"

// One tokenizer for all agents and models, runtime-wide. "http" may be
// selected with tokenizer.http.model naming a configured model whose
// endpoint/auth is used. Not part of the per-agent policy.
tokenizer: agentic.#Tokenizer & {
	@agentic(tokenizer)
	provider: "local"
	local: encoding: "o200k_base"
}

package agentic

#Tokenizer: {
	provider: "local" | "http" | *"local"
	local: {
		encoding?: "o200k_base" | "cl100k_base" | "r50k_base" | "p50k_base" | "p50k_edit" | "gpt2"
	}
	http: {
		model?:    string
		endpoint?: string
	}
}

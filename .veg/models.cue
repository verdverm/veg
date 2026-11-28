package config


models: [string]~(n, _): {
  @agentic(model)
  name: string| *n
  id: string | *n
  provider: string | *"openai"

  // OpenAI-compatible gateway holding the credentials
  baseurl: string

  // other settings
}

models: {
  "gemma-4":   { id: "gemma4:31b",     baseurl: "http://nitrogen-lan:11434/v1"}
  "qwen-3.6": { id: "qwen3.6:35b-a3b", baseurl: "http://nitrogen-lan:11434/v1"}
}


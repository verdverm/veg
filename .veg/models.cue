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
  "primary":   { id: "primary",     baseurl: "http://192.168.4.26:31604/v1"},
  "qwen-flash":   { id: "qwen-flash",     baseurl: "http://192.168.4.26:31604/v1"},
  "glm-5.3-flash":   { id: "opencode_go/glm-5.3-flash",     baseurl: "http://192.168.4.26:31604/v1"},
}


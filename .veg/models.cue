package config

models: [string]~(n,_): {
	@agentic(model)
	name:     string | *n
	id:       string | *n
	provider: string | *"openai"

	// OpenAI-compatible gateway holding the credentials
	baseurl: string

	// Defaults inherited by each model; global/provider settings may override.
	authHeader?: string
	authEnvVar?: string
	// prefix prepended to the secret from authEnvVar, e.g. "Bearer "
	authPrefix?:    string
	sessionHeader?: string

	// extra headers set on every provider request, e.g. "X-Foo": "bar"
	headers?: [string]: string

	// other settings
}

models: {
	"primary":       {id: "primary", baseurl: "http://192.168.4.26:31604/v1"}
	"qwen4-35b":     {id: "qwen4-35b", baseurl: "http://192.168.4.26:31604/v1"}
	"qwen-flash":    {id: "qwen-flash", baseurl: "http://192.168.4.26:31604/v1"}
	"qwen-max":      {id: "opencode_go/qwen4-max", baseurl: "http://192.168.4.26:31604/v1"}
	"glm-5.3":       {id: "opencode_go/glm-5.3", baseurl: "http://192.168.4.26:31604/v1"}
	"glm-5.4":       {id: "opencode_go/glm-5.4", baseurl: "http://192.168.4.26:31604/v1"}
	"glm-5.3-flash": {id: "opencode_go/glm-5.3-flash", baseurl: "http://192.168.4.26:31604/v1"}
	"kimi-k3.1-pro": {id: "opencode_go/kimi-k3.1-pro", baseurl: "http://192.168.4.26:31604/v1"}
}

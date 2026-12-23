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
	[string]: {
		baseurl:    "http://192.168.4.26:31604/v1"
		authHeader: "Authorization"
		authPrefix: "Bearer "
		authEnvVar: "GOMODEL_API_KEY"
	}

	// homelab
	"l-qwen":    {id: "qwen-flash"}
	"nemochonk": {id: "nemochonk"}

	// vendors
	"ds4f":  {id: "opencode_go/deepseek-v4.1-flash"}
	"glm":   {id: "opencode_go/glm-5.3"}
	"glmf":  {id: "opencode_go/glm-5.3-flash"}
	"kimi":  {id: "opencode_go/kimi-k3.1-pro"}
	"kimif": {id: "opencode_go/kimi-k3.2-flash"}
	"mmax":  {id: "opencode_go/minimax-m4"}
	"mmaxf": {id: "opencode_go/minimax-m3.1-flash"}
	"qwen":  {id: "opencode_go/qwen4-max"}
	"qwenf": {id: "opencode_go/qwen3.8-flash"}

	// legacy names for session stata / metadata
	"qwen-flash":         {id: "qwen-flash", hidden: true}
	"primary":            {id: "primary", hidden: true}
	"qwen4-35b":          {id: "qwen4-35b", hidden: true}
	"qwen-max":           {id: "opencode_go/qwen4-max", hidden: true}
	"glm-5.3":            {id: "opencode_go/glm-5.3", hidden: true}
	"glm-5.4":            {id: "opencode_go/glm-5.4", hidden: true}
	"glm-5.3-flash":      {id: "opencode_go/glm-5.3-flash", hidden: true}
	"kimi-k3.1-pro":      {id: "opencode_go/kimi-k3.1-pro", hidden: true}
	"deepseek-4.1-flash": {id: "opencode_go/deepseek-v4.1-flash", hidden: true}

}

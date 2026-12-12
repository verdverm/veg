package agents

import "github.com/verdverm/veg/pkg/agent/config"

// ResolveModel applies global, provider, and model HTTP settings in that order.
func ResolveModel(defaults config.SessionDefaults, providers map[string]config.Model, m config.Model) config.Model {
	merged := config.Model{
		AuthHeader:    "Authorization",
		AuthEnvVar:    "OPENAI_API_KEY",
		SessionHeader: "X-Session-ID",
	}
	apply := func(authHeader, authEnvVar, sessionHeader string) {
		if authHeader != "" {
			merged.AuthHeader = authHeader
		}
		if authEnvVar != "" {
			merged.AuthEnvVar = authEnvVar
		}
		if sessionHeader != "" {
			merged.SessionHeader = sessionHeader
		}
	}
	apply(defaults.AuthHeader, defaults.AuthEnvVar, defaults.SessionHeader)
	p := providers[m.Provider]
	apply(p.AuthHeader, p.AuthEnvVar, p.SessionHeader)
	apply(m.AuthHeader, m.AuthEnvVar, m.SessionHeader)
	m.AuthHeader = merged.AuthHeader
	m.AuthEnvVar = merged.AuthEnvVar
	m.SessionHeader = merged.SessionHeader
	return m
}

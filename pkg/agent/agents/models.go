package agents

import (
	"maps"

	"github.com/verdverm/veg/pkg/agent/config"
)

// ResolveModel applies global, provider, and model HTTP settings in that order.
func ResolveModel(defaults config.SessionDefaults, providers map[string]config.Model, m config.Model) config.Model {
	// merged starts from the model itself; resolution layers on top of it.
	merged := m
	apply := func(authHeader, authEnvVar, sessionHeader, authPrefix string, headers map[string]string) {
		if authHeader != "" {
			merged.AuthHeader = authHeader
		}
		if authEnvVar != "" {
			merged.AuthEnvVar = authEnvVar
		}
		if sessionHeader != "" {
			merged.SessionHeader = sessionHeader
		}
		if authPrefix != "" {
			merged.AuthPrefix = authPrefix
		}
		for k, v := range headers {
			if merged.Headers == nil {
				merged.Headers = make(map[string]string)
			}
			merged.Headers[k] = v
		}
	}
	apply(defaults.AuthHeader, defaults.AuthEnvVar, defaults.SessionHeader, defaults.AuthPrefix, defaults.Headers)
	p := providers[m.Provider]
	apply(p.AuthHeader, p.AuthEnvVar, p.SessionHeader, p.AuthPrefix, p.Headers)
	apply(m.AuthHeader, m.AuthEnvVar, m.SessionHeader, m.AuthPrefix, m.Headers)
	merged.Headers = maps.Clone(merged.Headers)
	m.AuthHeader = merged.AuthHeader
	m.AuthEnvVar = merged.AuthEnvVar
	m.SessionHeader = merged.SessionHeader
	m.AuthPrefix = merged.AuthPrefix
	m.Headers = merged.Headers
	return m
}

package agents

import (
	"github.com/verdverm/veg/pkg/agent/config"
)

// ResolveModel applies global, provider, and model HTTP settings in that order.
// Later layers win for fields they set; header maps merge key-wise in the same
// order.
func ResolveModel(defaults config.SessionDefaults, providers map[string]config.Model, m config.Model) config.Model {
	out := config.Model{Name: m.Name, Id: m.Id, Provider: m.Provider, BaseURL: m.BaseURL}
	merge := func(authHeader, authEnvVar, sessionHeader, authPrefix string, headers map[string]string) {
		if authHeader != "" {
			out.AuthHeader = authHeader
		}
		if authEnvVar != "" {
			out.AuthEnvVar = authEnvVar
		}
		if sessionHeader != "" {
			out.SessionHeader = sessionHeader
		}
		if authPrefix != "" {
			out.AuthPrefix = authPrefix
		}
		for k, v := range headers {
			if out.Headers == nil {
				out.Headers = make(map[string]string)
			}
			out.Headers[k] = v
		}
	}

	merge(defaults.AuthHeader, defaults.AuthEnvVar, defaults.SessionHeader, defaults.AuthPrefix, defaults.Headers)
	p := providers[m.Provider]
	merge(p.AuthHeader, p.AuthEnvVar, p.SessionHeader, p.AuthPrefix, p.Headers)
	merge(m.AuthHeader, m.AuthEnvVar, m.SessionHeader, m.AuthPrefix, m.Headers)

	return out
}

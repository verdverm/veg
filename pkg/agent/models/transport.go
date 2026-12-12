package models

import (
	"maps"
	"net/http"
	"os"

	"google.golang.org/adk/v2/agent"

	"github.com/verdverm/veg/pkg/agent/config"
)

type HeaderConfig struct {
	AuthHeader    string
	AuthEnvVar    string
	AuthPrefix    string
	SessionHeader string
	Headers       map[string]string
}

func NewHeaderConfig(m config.Model) HeaderConfig {
	return HeaderConfig{
		AuthHeader:    m.AuthHeader,
		AuthEnvVar:    m.AuthEnvVar,
		AuthPrefix:    m.AuthPrefix,
		SessionHeader: m.SessionHeader,
		Headers:       maps.Clone(m.Headers),
	}
}

// headerTransport applies configured provider authentication and session
// forwarding without placing credentials in model configuration.
type headerTransport struct {
	base   http.RoundTripper
	config HeaderConfig
}

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	if t.config.AuthHeader != "" && t.config.AuthEnvVar != "" {
		if key := os.Getenv(t.config.AuthEnvVar); key != "" {
			req.Header.Set(t.config.AuthHeader, t.config.AuthPrefix+key)
		}
	}
	if t.config.SessionHeader != "" {
		if identity, ok := agent.IdentityFromContext(req.Context()); ok && identity.SessionID != "" {
			req.Header.Set(t.config.SessionHeader, identity.SessionID)
		}
	}
	for k, v := range t.config.Headers {
		req.Header.Set(k, v)
	}
	return t.base.RoundTrip(req)
}

func newHTTPClient(config HeaderConfig) *http.Client {
	return &http.Client{Transport: headerTransport{base: http.DefaultTransport, config: config}}
}

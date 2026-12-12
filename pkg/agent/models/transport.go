package models

import (
	"net/http"
	"os"

	"google.golang.org/adk/v2/agent"

	"github.com/verdverm/veg/pkg/agent/config"
)

type HeaderConfig struct {
	AuthHeader    string
	AuthEnvVar    string
	SessionHeader string
}

func NewHeaderConfig(m config.Model) HeaderConfig {
	return HeaderConfig{
		AuthHeader:    m.AuthHeader,
		AuthEnvVar:    m.AuthEnvVar,
		SessionHeader: m.SessionHeader,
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
			req.Header.Set(t.config.AuthHeader, "Bearer "+key)
		}
	}
	if t.config.SessionHeader != "" {
		if identity, ok := agent.IdentityFromContext(req.Context()); ok && identity.SessionID != "" {
			req.Header.Set(t.config.SessionHeader, identity.SessionID)
		}
	}
	return t.base.RoundTrip(req)
}

func newHTTPClient(config HeaderConfig) *http.Client {
	return &http.Client{Transport: headerTransport{base: http.DefaultTransport, config: config}}
}

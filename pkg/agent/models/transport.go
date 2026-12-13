package models

import (
	"context"
	"maps"
	"net/http"
	"os"

	"github.com/openai/openai-go/v3/option"
	"google.golang.org/adk/v2/agent"

	"github.com/verdverm/veg/pkg/agent/config"
)

type HeaderConfig struct {
	AuthHeader    string
	AuthEnvVar    string
	AuthPrefix    string
	SessionHeader string
	Headers       map[string]string

	// Dynamic sources extra per-session headers from the request context,
	// e.g. dashboard filters. Keys set here override the static ones.
	Dynamic []func(context.Context) (string, string, bool)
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

// headerMiddleware applies configured provider authentication, session
// forwarding, and per-request headers without placing credentials in model
// configuration. It runs per request so env secrets and session context are
// read at send time.
func headerMiddleware(config HeaderConfig) option.Middleware {
	return func(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
		req = req.Clone(req.Context())
		if config.AuthHeader != "" && config.AuthEnvVar != "" {
			if key := os.Getenv(config.AuthEnvVar); key != "" {
				req.Header.Set(config.AuthHeader, config.AuthPrefix+key)
			}
		}
		if config.SessionHeader != "" {
			if identity, ok := agent.IdentityFromContext(req.Context()); ok && identity.SessionID != "" {
				req.Header.Set(config.SessionHeader, identity.SessionID)
			}
		}
		for k, v := range config.Headers {
			req.Header.Set(k, v)
		}
		for _, src := range config.Dynamic {
			if k, v, ok := src(req.Context()); ok && k != "" {
				req.Header.Set(k, v)
			}
		}
		return next(req)
	}
}

// headersOptions returns openai-go request options applying the header config.
// These go through ClientConfig.Options so the SDK keeps its own client setup.
func headersOptions(config HeaderConfig) []option.RequestOption {
	return []option.RequestOption{option.WithMiddleware(headerMiddleware(config))}
}

// middlewareTransport adapts headerMiddleware to an http.Client for plain HTTP
// callers outside the openai-go requestconfig path (e.g. the tokenizer).
type middlewareTransport struct {
	config HeaderConfig
	base   http.RoundTripper
}

func (t middlewareTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return headerMiddleware(t.config)(req, t.base.RoundTrip)
}

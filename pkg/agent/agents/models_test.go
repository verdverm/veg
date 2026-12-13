package agents

import (
	"testing"

	"github.com/verdverm/veg/pkg/agent/config"
)

func TestResolveModel(t *testing.T) {
	defaults := config.SessionDefaults{
		AuthHeader: "Authorization", AuthEnvVar: "GLOBAL_KEY", SessionHeader: "X-Session-ID",
		Headers: map[string]string{"X-Default": "def"},
	}
	providers := map[string]config.Model{
		"custom": {
			AuthHeader: "X-API-Key", AuthEnvVar: "PROVIDER_KEY", SessionHeader: "X-Conversation",
			Headers: map[string]string{"X-Provider": "prov"},
		},
	}
	model := ResolveModel(defaults, providers, config.Model{Provider: "custom"})
	if model.AuthHeader != "X-API-Key" || model.AuthEnvVar != "PROVIDER_KEY" || model.SessionHeader != "X-Conversation" {
		t.Fatalf("provider defaults not applied: %+v", model)
	}
	if model.Headers["X-Default"] != "def" || model.Headers["X-Provider"] != "prov" {
		t.Fatalf("header map merge failed: %v", model.Headers)
	}
	model = ResolveModel(defaults, providers, config.Model{
		Provider: "custom", AuthHeader: "X-Custom", AuthEnvVar: "MODEL_KEY", SessionHeader: "X-Model-Session",
		Headers: map[string]string{"X-Model": "model", "X-Provider": "override"},
	})
	if model.AuthHeader != "X-Custom" || model.AuthEnvVar != "MODEL_KEY" || model.SessionHeader != "X-Model-Session" {
		t.Fatalf("model overrides not preserved: %+v", model)
	}
	if model.Headers["X-Model"] != "model" || model.Headers["X-Provider"] != "override" || model.Headers["X-Default"] != "def" {
		t.Fatalf("model header overrides not applied: %v", model.Headers)
	}
	// nothing configured means no auth settings at all
	bare := ResolveModel(config.SessionDefaults{}, nil, config.Model{Name: "local"})
	if bare.AuthHeader != "" || bare.AuthEnvVar != "" || bare.AuthPrefix != "" || bare.SessionHeader != "" {
		t.Fatalf("empty config should leave auth unset: %+v", bare)
	}
	// auth prefix flows through the merge
	prefixed := ResolveModel(
		config.SessionDefaults{AuthHeader: "Authorization", AuthEnvVar: "GATEWAY_KEY", AuthPrefix: "Bearer "},
		nil,
		config.Model{Provider: "other"},
	)
	if prefixed.AuthPrefix != "Bearer " {
		t.Fatalf("auth prefix not applied: %+v", prefixed)
	}
}

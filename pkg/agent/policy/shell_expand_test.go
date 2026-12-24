package policy

import (
	"testing"

	"github.com/verdverm/veg/pkg/agent/config"
)

func TestAuthorizeExecWithEnvVars(t *testing.T) {
	p, err := Compile(config.Policy{Permissions: config.Permissions{
		"exec": {
			Features: config.ExecFeatures{AllowExpansions: true},
			Patterns: []config.PermissionPattern{
				{Pattern: `.*`, Effect: config.PermissionAllow},
				{Pattern: `^touch`, Effect: config.PermissionDenyStrict},
			},
		},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v := p.AuthorizeExec("printf '%s' $CMD", []string{"CMD=touch"}); !v.Allowed() {
		t.Fatalf("benign script refused: %+v", v)
	}
	if v := p.AuthorizeExec("$CMD marker", []string{"CMD=touch"}); v.Kind != Deny {
		t.Fatalf("env-expanded command not refused: %+v", v)
	}
	if v := p.AuthorizeExec("$CMD hello", []string{"CMD=echo"}); !v.Allowed() {
		t.Fatalf("safe env-expanded command denied: %+v", v)
	}
	pAssign, err := Compile(config.Policy{Permissions: config.Permissions{
		"exec": {
			Features: config.ExecFeatures{AllowExpansions: true, AllowSequences: true},
			Patterns: []config.PermissionPattern{
				{Pattern: `^(echo|&)|^echo|.*`, Effect: config.PermissionAllow},
				{Pattern: `^touch`, Effect: config.PermissionDenyStrict},
			},
		},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v := pAssign.AuthorizeExec("X=touch; $X marker", nil); v.Kind != Deny {
		t.Fatalf("script-local assignment expansion not checked: %+v", v)
	}
}

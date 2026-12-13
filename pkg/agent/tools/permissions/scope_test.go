package permissions

import (
	"testing"

	"github.com/verdverm/veg/pkg/agent/config"
)

// execFeatures alone must not arm a pattern policy: the whole agent is left
// unrestricted, including other tools and their settings.
func TestExecFeaturesOnlyDoesNotBlockEverything(t *testing.T) {
	p, err := Compile(config.Permissions{
		"exec": {ExecFeatures: config.ExecFeatures{AllowEvaluation: false}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ tool, resource string }{
		{"exec", "go build ./..."},
		{"fs_read", "docs/guide.md"},
		{"fs_write", "src/main.go"},
		{"fs_del", "build/artifact"},
	} {
		if d := p.Authorize(tc.tool, tc.resource); !d.Allowed || d.Filter {
			t.Fatalf("%s %q: %+v", tc.tool, tc.resource, d)
		}
	}
	if d, s := p.AuthorizeExecPaths([]string{"src/main.go"}); s || len(d) != 0 {
		t.Fatalf("exec changes blocked: %v %v", d, s)
	}
}

// execFeatures still rejects disabled shell constructs without any patterns.
func TestExecFeaturesOnlyStillChecksShellFeatures(t *testing.T) {
	p, err := Compile(config.Permissions{
		"exec": {ExecFeatures: config.ExecFeatures{AllowPipelines: false}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	d := p.Authorize("exec", "echo x | cat")
	if d.Allowed || d.Rule.Pattern != "<invalid shell script>" {
		t.Fatalf("%+v", d)
	}
	if !p.Authorize("exec", "echo x").Allowed {
		t.Fatal("plain command was denied")
	}
}

// Configuring one selector must not restrict another tool, even when that
// other tool has no patterns at all.
func TestSelectorDoesNotLeakToOtherTools(t *testing.T) {
	p, err := Compile(config.Permissions{
		"exec":     {Patterns: []config.PermissionPattern{{Pattern: `^go$`, Effect: "allow"}}},
		"fs_read":  {Patterns: []config.PermissionPattern{{Pattern: "**", Effect: "deny"}}},
		"fs_write": {},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Authorize("fs_write", "anything").Allowed {
		t.Fatal("fs_write was restricted by an unrelated selector")
	}
	if p.Authorize("fs_read", "anything").Allowed {
		t.Fatal("fs_read deny did not apply")
	}
	if p.Authorize("exec", "go build").Allowed {
		t.Fatal("exec patterns did not apply")
	}
	if !p.Authorize("fs_list", "anything").Allowed {
		t.Fatal("fs_list was restricted")
	}
}

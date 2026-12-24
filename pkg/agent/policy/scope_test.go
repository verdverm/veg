package policy

import (
	"testing"

	"github.com/verdverm/veg/pkg/agent/config"
)

func scopePolicy(t *testing.T, perms config.Permissions) *Policy {
	t.Helper()
	return compilePerms(t, perms)
}

// permissive reports whether an authorization check allowed the resource.
func permissive(v Verdict) bool { return v.Kind == Allow }

// filtered reports whether the resource was excluded from results.
func filtered(v Verdict) bool { return v.Kind == Filter }

// features alone must not arm a pattern policy: the whole agent is left
// unrestricted, including other tools and their settings.
func TestExecFeaturesOnlyDoesNotBlockEverything(t *testing.T) {
	p := scopePolicy(t, config.Permissions{
		"exec": {Features: config.ExecFeatures{AllowEvaluation: false}},
	})
	for _, tc := range []struct{ tool, resource string }{
		{"exec", "go build ./..."},
		{"fs_read", "docs/guide.md"},
		{"fs_write", "src/main.go"},
		{"fs_del", "build/artifact"},
	} {
		if d := p.Authorize(tc.tool, tc.resource); !permissive(d) {
			t.Fatalf("%s %q: %+v", tc.tool, tc.resource, d)
		}
	}
	if d, s := p.AuthorizeExecPaths([]string{"src/main.go"}); s || len(d) != 0 {
		t.Fatalf("exec changes blocked: %v %v", d, s)
	}
}

// features still rejects disabled shell constructs without any patterns.
func TestExecFeaturesOnlyStillChecksShellFeatures(t *testing.T) {
	p := scopePolicy(t, config.Permissions{
		"exec": {Features: config.ExecFeatures{AllowPipelines: false}},
	})
	d := p.Authorize("exec", "echo x | cat")
	if permissive(d) || d.Rule.Pattern != "<invalid shell script>" {
		t.Fatalf("%+v", d)
	}
	if !permissive(p.Authorize("exec", "echo x")) {
		t.Fatal("plain command was denied")
	}
}

// Configuring one selector must not restrict another tool, even when that
// other tool has no patterns at all.
func TestSelectorDoesNotLeakToOtherTools(t *testing.T) {
	p := scopePolicy(t, config.Permissions{
		"exec":     {Patterns: []config.PermissionPattern{{Pattern: `^go$`, Effect: "allow"}}},
		"fs_read":  {Patterns: []config.PermissionPattern{{Pattern: "**", Effect: "deny"}}},
		"fs_write": {},
	})
	if !permissive(p.Authorize("fs_write", "anything")) {
		t.Fatal("fs_write was restricted by an unrelated selector")
	}
	if permissive(p.Authorize("fs_read", "anything")) {
		t.Fatal("fs_read deny did not apply")
	}
	if permissive(p.Authorize("exec", "go build")) {
		t.Fatal("exec patterns did not apply")
	}
	if !permissive(p.Authorize("fs_list", "anything")) {
		t.Fatal("fs_list was restricted")
	}
}

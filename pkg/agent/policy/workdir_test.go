package policy

import (
	"testing"

	"github.com/verdverm/veg/pkg/agent/config"
)

func TestFilesystemWorkdirRelativeAndAbsoluteEquivalence(t *testing.T) {
	p, err := Compile(config.Policy{Permissions: config.Permissions{
		"fs_*": {Patterns: []config.PermissionPattern{
			{Pattern: "**", Effect: "allow"},
			{Pattern: "/work/**", Effect: "allow"},
			{Pattern: ".extern/**", Effect: "deny"},
			{Pattern: "extensions/**", Effect: "deny"},
			{Pattern: "/go/**", Effect: "allow"},
			{Pattern: "/**", Effect: "deny"},
		}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		rel, abs string
		want     Kind
	}{
		{".git/index", "/work/.git/index", Allow},
		{"pkg/a.go", "/work/pkg/a.go", Allow},
		{".extern/x", "/work/.extern/x", Deny},
		{"extensions/y", "/work/extensions/y", Deny},
	}
	for _, tc := range cases {
		for _, path := range []string{tc.rel, tc.abs} {
			for _, tool := range []string{"fs_write", "fs_edit", "fs_del", "fs_read"} {
				if v := p.Authorize(tool, path); v.Kind != tc.want {
					t.Errorf("Authorize(%s, %q) = %s (rule %q), want %s", tool, path, v.Kind, v.Rule.Pattern, tc.want)
				}
			}
		}
	}
	if v := p.Authorize("fs_write", "/go/pkg/mod/x"); v.Kind != Allow {
		t.Fatalf("/go path = %s, want allow", v.Kind)
	}
	if v := p.Authorize("fs_write", "/etc/passwd"); v.Kind != Deny {
		t.Fatalf("/etc path = %s, want deny", v.Kind)
	}
}

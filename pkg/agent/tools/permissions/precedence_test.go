package permissions

import (
	"testing"

	"github.com/verdverm/veg/pkg/agent/config"
)

func patterns(entries ...any) []config.PermissionPattern {
	patterns := make([]config.PermissionPattern, 0, len(entries)/2)
	for i := 0; i < len(entries); i += 2 {
		patterns = append(patterns, config.PermissionPattern{
			Pattern: entries[i].(string),
			Effect:  config.PermissionEffect(entries[i+1].(string)),
		})
	}
	return patterns
}

func TestFilesystemComplexPrecedence(t *testing.T) {
	tests := []struct {
		name      string
		patterns  []config.PermissionPattern
		tool      string
		resource  string
		allowed   bool
		filter    bool
		matched   string
		normalize string
	}{
		{
			name:     "broad allow then nested deny then final deny",
			patterns: patterns("docs/**", "allow", "docs/images/**", "deny", "**", "deny"),
			tool:     "fs_read", resource: "docs/guide.md", allowed: true, matched: "docs/**",
		},
		{
			name:     "broad deny then directory allow then nested deny",
			patterns: patterns("docs/images/**", "deny", "docs/**", "allow", "**", "deny"),
			tool:     "fs_read", resource: "docs/images/logo.svg", matched: "docs/images/**",
		},
		{
			name:     "directory allow overrides broad deny",
			patterns: patterns("docs/images/**", "deny", "docs/**", "allow", "**", "deny"),
			tool:     "fs_read", resource: "docs/readme.md", allowed: true, matched: "docs/**",
		},
		{
			name:     "nested directory allow overrides broad deny",
			patterns: patterns("docs/images/**", "deny", "docs/**", "allow", "**", "deny"),
			tool:     "fs_read", resource: "docs/assets/logo.svg", allowed: true, matched: "docs/**",
		},
		{
			name:     "deeper allow overrides broad deny",
			patterns: patterns("**", "deny", "docs/**", "deny", "docs/public/**", "allow"),
			tool:     "fs_read", resource: "docs/public/index.md", allowed: true, matched: "docs/public/**",
		},
		{
			name:     "broad allow does not override deeper allow",
			patterns: patterns("docs/public/**", "allow", "docs/**", "allow"),
			tool:     "fs_read", resource: "docs/public/index.md", allowed: true, matched: "docs/public/**",
		},
		{
			name:     "deeper allow overrides broad deny",
			patterns: patterns("docs/public/**", "allow", "docs/**", "deny"),
			tool:     "fs_read", resource: "docs/public/index.md", allowed: true, matched: "docs/public/**",
		},
		{
			name:     "broad allow does not override deeper deny filter",
			patterns: patterns("docs/**", "deny-filter", "**", "allow"),
			tool:     "fs_read", resource: "docs/private/key.txt", filter: true, matched: "docs/**",
		},
		{
			name:     "normalization reaches denied nested path",
			patterns: patterns("docs/images/**", "deny", "docs/**", "allow", "**", "deny"),
			tool:     "fs_read", resource: "docs/public/../images/logo.svg", matched: "docs/images/**", normalize: "docs/images/logo.svg",
		},
		{
			name:     "normalization cannot escape denied root",
			patterns: patterns("**", "allow", "/etc/**", "deny"),
			tool:     "fs_read", resource: "/work/../../etc/passwd", matched: "/etc/**", normalize: "/etc/passwd",
		},
		{
			name:     "single star does not cross directory boundary",
			patterns: patterns("docs/*", "allow", "**", "deny"),
			tool:     "fs_read", resource: "docs/nested/guide.md", matched: "**",
		},
		{
			name:     "deeper allow overrides broad deny",
			patterns: patterns("**", "deny", "docs/**", "allow"),
			tool:     "fs_read", resource: "docs/nested/guide.md", allowed: true, matched: "docs/**",
		},
		{
			name:     "directory name is not a recursive glob",
			patterns: patterns("**", "deny", "docs/", "allow"),
			tool:     "fs_read", resource: "docs/guide.md", matched: "**",
		},
		{
			name:     "dotfile example remains denied by earlier broad deny",
			patterns: patterns("**/.env*", "deny", "**/.env.example", "allow", "**", "allow"),
			tool:     "fs_read", resource: "config/.env.example", matched: "**/.env*",
		},
		{
			name:     "nested dotfile remains denied",
			patterns: patterns("**/.env*", "deny", "**/.env.example", "allow", "**", "allow"),
			tool:     "fs_read", resource: "config/.env.production", matched: "**/.env*",
		},
		{
			// Only fs_read has patterns, so fs_write is unrestricted.
			name:     "rules for another tool do not restrict this tool",
			patterns: patterns("docs/**", "allow", "**", "deny"),
			tool:     "fs_write", resource: "docs/guide.md", allowed: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := Compile(config.Permissions{
				"fs_read": {Patterns: tt.patterns},
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			d := p.Authorize(tt.tool, tt.resource)
			if d.Allowed != tt.allowed || d.Filter != tt.filter {
				t.Fatalf("decision = %+v", d)
			}
			if d.Rule.Pattern != tt.matched {
				t.Fatalf("matched %q, want %q; decision = %+v", d.Rule.Pattern, tt.matched, d)
			}
			if tt.normalize != "" && d.Resource != tt.normalize {
				t.Fatalf("resource = %q, want %q", d.Resource, tt.normalize)
			}
		})
	}
}

func TestFilesystemToolSelectorPrecedence(t *testing.T) {
	p, err := Compile(config.Permissions{
		"*":       {Patterns: patterns("**", "allow")},
		"fs_*":    {Patterns: patterns("docs/**", "allow")},
		"fs_read": {Patterns: patterns("docs/private/**", "deny-filter")},
		"exec":    {Patterns: patterns("^git status$", "allow")},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, tool, resource, matched string
		allowed, filter               bool
	}{
		{name: "filesystem group overrides wildcard", tool: "fs_write", resource: "docs/new.md", matched: "docs/**", allowed: true},
		{name: "exact tool overrides group", tool: "fs_read", resource: "docs/private/key", matched: "docs/private/**", filter: true},
		{name: "wildcard allows unrelated filesystem tool", tool: "fs_del", resource: "src/main.go", matched: "**", allowed: true},
		{name: "exec has independent patterns", tool: "exec", resource: "git status", matched: "^git status$", allowed: true},
		{name: "unmatched exec remains denied", tool: "exec", resource: "git push", matched: "<unmatched>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := p.Authorize(tt.tool, tt.resource)
			if d.Allowed != tt.allowed || d.Filter != tt.filter || d.Rule.Pattern != tt.matched {
				t.Fatalf("decision = %+v, want allowed=%v filter=%v matched=%q", d, tt.allowed, tt.filter, tt.matched)
			}
		})
	}
}

func TestFilesystemBatchStrictDenyDoesNotMutateRequests(t *testing.T) {
	p, err := Compile(config.Permissions{
		"fs_read": {Patterns: patterns("docs/images/**", "deny", "**", "allow")},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"requests": []any{
		map[string]any{"path": "docs/guide.md"},
		map[string]any{"path": "docs/images/secret.png"},
		map[string]any{"path": "src/main.go"},
	}}

	result := p.GuardToolCall("fs_read", args)
	if result["permission"] != "denied" || result["resource"] != "docs/images/secret.png" {
		t.Fatalf("result = %#v", result)
	}
	requests := args["requests"].([]any)
	if len(requests) != 3 {
		t.Fatalf("strict denial changed batch: %#v", requests)
	}
	for i, item := range requests {
		req := item.(map[string]any)
		if _, found := req["permissionOriginalIndex"]; found {
			t.Fatalf("request %d was mutated before strict denial: %#v", i, req)
		}
	}
}

package permissions

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/verdverm/veg/pkg/agent/config"
)

func testPermissions(rules []config.PermissionRule) config.Permissions {
	p := make(config.Permissions)
	for _, rule := range rules {
		t := p[rule.Tool]
		t.Patterns = append(t.Patterns, rule.PermissionPattern)
		p[rule.Tool] = t
	}
	return p
}

func permissionsForTest(rules []config.PermissionRule) *config.Permissions {
	p := testPermissions(rules)
	return &p
}

func mustCompile(t *testing.T, rules ...config.PermissionRule) *Policy {
	t.Helper()
	p, e := Compile(testPermissions(rules), nil)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func TestCompileValidation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rule     config.PermissionRule
		contains string
	}{
		{"selector", config.PermissionRule{Tool: "bogus", PermissionPattern: config.PermissionPattern{Pattern: "*", Effect: "allow"}}, "selector"},
		{"effect", config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "*", Effect: "ask"}}, "effect"},
		{"glob", config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "[", Effect: "allow"}}, "glob"},
		{"regexp", config.PermissionRule{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: "[", Effect: "allow"}}, "regexp"},
		{"wildcard pattern", config.PermissionRule{Tool: "*", PermissionPattern: config.PermissionPattern{Pattern: "[", Effect: "allow"}}, "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, e := Compile(testPermissions([]config.PermissionRule{tc.rule}), nil)
			if e == nil || !strings.Contains(e.Error(), tc.contains) {
				t.Fatalf("error = %v", e)
			}
		})
	}
}
func TestCompileAgentOverrideAndNormalizesDeny(t *testing.T) {
	project := config.Permissions{
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: "**", Effect: "allow"}}},
	}
	agent := config.Permissions{
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: ".env", Effect: "deny"}}},
	}
	p, e := Compile(project, &agent)
	if e != nil {
		t.Fatal(e)
	}
	project["fs_read"] = config.ToolPermissions{Patterns: []config.PermissionPattern{{Pattern: "changed", Effect: "allow"}}}
	if len(p.selectors["fs_read"].rules) != 1 {
		t.Fatal("compiled policy aliases caller storage")
	}
	d := p.Authorize("fs_read", ".env")
	if d.Allowed || d.Filter || d.Rule.Effect != "deny" {
		t.Fatalf("decision = %+v", d)
	}
}

func TestCompileUsesProjectDefaults(t *testing.T) {
	project := config.Permissions{
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: "docs/**", Effect: "allow"}}},
	}
	p, err := Compile(project, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Authorize("fs_read", "docs/a.md").Allowed {
		t.Fatal("project defaults were not used")
	}
	if p.Authorize("fs_read", ".env").Allowed {
		t.Fatal("unmatched resource was allowed")
	}

	empty := config.Permissions{}
	p, err = Compile(project, &empty)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Authorize("fs_read", ".env").Allowed {
		t.Fatal("explicit empty agent permissions did not replace defaults")
	}
}

func TestAuthorize(t *testing.T) {
	permissions := testPermissions([]config.PermissionRule{
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "docs/**", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "docs/private/**", Effect: "deny-filter"}},
		config.PermissionRule{Tool: "fs_write", PermissionPattern: config.PermissionPattern{Pattern: ".env", Effect: "deny"}},
		config.PermissionRule{Tool: "fs_*", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		config.PermissionRule{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: `^(go test|git diff)`, Effect: "allow"}},
		config.PermissionRule{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: `(?m)^printf`, Effect: "allow"}},
		config.PermissionRule{Tool: "*", PermissionPattern: config.PermissionPattern{Pattern: "(?s).*", Effect: "allow"}},
	})
	permissions["exec"] = config.ToolPermissions{
		Patterns: permissions["exec"].Patterns,
		Features: config.ExecFeatures{AllowSequences: true},
	}
	p, err := Compile(permissions, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, tool, path string
		allow, filter    bool
	}{{"normalized allow", "fs_read", "./docs/a.md", true, false}, {"nested glob", "fs_read", "docs/a/b.md", true, false}, {"last match filter", "fs_read", "docs/private/a", false, true}, {"strict", "fs_write", ".env", false, false}, {"exec regexp allow", "exec", "go test ./...", true, false}, {"exec multiline allow", "exec", "echo x\nprintf y", true, false}, {"exec anchored regexp", "exec", "go test *", true, false}} {
		t.Run(tc.name, func(t *testing.T) {
			d := p.Authorize(tc.tool, tc.path)
			if d.Allowed != tc.allow || d.Filter != tc.filter {
				t.Fatalf("%+v", d)
			}
		})
	}
	var nilPolicy *Policy
	if !nilPolicy.Authorize("fs_write", ".env").Allowed {
		t.Fatal("nil policy")
	}
	empty := mustCompile(t)
	if !empty.Authorize("fs_read", "").Allowed {
		t.Fatal("empty policy")
	}
	if !p.Authorize("unknown", "x").Allowed {
		t.Fatal("unsupported tool")
	}
	for _, path := range []string{"", "bad\x00path"} {
		d := p.Authorize("fs_read", path)
		if d.Allowed || d.Rule.Pattern != "<malformed resource>" {
			t.Fatalf("%q: %+v", path, d)
		}
	}
}
func TestFirstMatchingDenyIsTerminal(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "docs/private/**", Effect: "deny"}},
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "docs/**", Effect: "allow"}},
	)
	d := p.Authorize("fs_read", "docs/private/key")
	if d.Allowed || d.Filter || d.Rule.Pattern != "docs/private/**" {
		t.Fatalf("later allow reopened first deny: %+v", d)
	}
	if !p.Authorize("fs_read", "docs/public/readme.md").Allowed {
		t.Fatal("non-matching deny blocked allow")
	}
}

func TestWildcardRegexpDoesNotBecomeGlob(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "*", PermissionPattern: config.PermissionPattern{Pattern: "(?s).*", Effect: "deny"}})
	if p.Authorize("exec", "echo x").Allowed {
		t.Fatal("regexp should match exec")
	}
	// "(?s).*" is a regexp for exec only; as a glob it matches nothing, so the
	// filesystem path falls through to the unmatched default.
	d := p.Authorize("fs_read", "x")
	if d.Allowed || d.Rule.Pattern != "<unmatched>" {
		t.Fatalf("%+v", d)
	}
}
func TestNormalizePath(t *testing.T) {
	for in, want := range map[string]string{"./a/../b": "b", "a\\b": "a/b", "/a/./b": "/a/b", ".": "."} {
		got, e := NormalizePath(in)
		if e != nil || got != want {
			t.Errorf("%q = %q %v", in, got, e)
		}
	}
	for _, in := range []string{"", "\x00"} {
		if _, e := NormalizePath(in); e == nil {
			t.Errorf("%q allowed", in)
		}
	}
}
func TestGuardToolCallResources(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "fs_*", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}}, config.PermissionRule{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: "(?s).*", Effect: "allow"}}, config.PermissionRule{Tool: "fs_grep", PermissionPattern: config.PermissionPattern{Pattern: "secret/**", Effect: "deny"}}, config.PermissionRule{Tool: "fs_glob", PermissionPattern: config.PermissionPattern{Pattern: "secret/**", Effect: "deny"}})
	for _, tc := range []struct{ tool, field, value string }{{"fs_grep", "path", "src"}, {"fs_glob", "glob", "src/**"}} {
		args := map[string]any{"requests": []any{map[string]any{tc.field: tc.value, "regexp": "x"}}}
		if got := p.GuardToolCall(tc.tool, args); got != nil {
			t.Fatalf("%s: %v", tc.tool, got)
		}
	}
	denied := p.GuardToolCall("fs_grep", map[string]any{"requests": []any{map[string]any{"path": "secret", "glob": "**"}}})
	if denied["permission"] != "denied" {
		t.Fatal("grep glob authorized instead of path")
	}
	denied = p.GuardToolCall("fs_glob", map[string]any{"requests": []any{map[string]any{"glob": "secret/**"}}})
	if denied["permission"] != "denied" {
		t.Fatal("glob expression not authorized")
	}
	if got := p.GuardToolCall("exec", map[string]any{"requests": []any{map[string]any{"script": "echo ok"}}}); got != nil {
		t.Fatal(got)
	}
}
func TestGuardToolCallMalformed(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "fs_*", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}})
	for name, args := range map[string]map[string]any{"missing": {}, "wrong requests": {"requests": "x"}, "wrong item": {"requests": []any{"x"}}, "missing path": {"requests": []any{map[string]any{}}}, "nonstring path": {"requests": []any{map[string]any{"path": 1}}}} {
		t.Run(name, func(t *testing.T) {
			got := p.GuardToolCall("fs_read", args)
			if got["permission"] != "denied" || !strings.Contains(got["error"].(string), "malformed") {
				t.Fatalf("%v", got)
			}
		})
	}
}
func TestGuardToolCallPrecedence(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}}, config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "strict", Effect: "deny-strict"}}, config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "filter", Effect: "deny-filter"}})
	args := map[string]any{"requests": []any{map[string]any{"path": "filter"}, map[string]any{"path": "strict"}, map[string]any{"path": "ok"}}}
	got := p.GuardToolCall("fs_read", args)
	if got["permission"] != "denied" || got["resource"] != "strict" {
		t.Fatalf("%v", got)
	}
	if len(args["requests"].([]any)) != 3 {
		t.Fatal("strict rejection mutated batch")
	}
}
func TestGuardFilteringAndMerge(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}}, config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: ".env*", Effect: "deny-filter"}})
	args := map[string]any{"requests": []any{map[string]any{"path": ".env"}, map[string]any{"path": "ok"}}}
	if got := p.GuardToolCall("fs_read", args); got != nil {
		t.Fatal(got)
	}
	result := map[string]any{"results": []any{map[string]any{"index": 0, "path": "ok"}}}
	p.MergeFilteredResults("fs_read", args, result)
	items := result["results"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["index"] != 0 || items[1].(map[string]any)["index"] != 1 || result["deniedCount"] != 1 || result["allowedCount"] != 1 {
		t.Fatalf("%#v", result)
	}
	all := map[string]any{"requests": []any{map[string]any{"path": ".env"}}}
	got := p.GuardToolCall("fs_read", all)
	if got["permission"] != "filtered" || got["deniedCount"] != 1 || got["allowedCount"] != 0 {
		t.Fatalf("%v", got)
	}
	clean := map[string]any{"requests": []any{map[string]any{"path": "ok"}}}
	if got := p.GuardToolCall("fs_read", clean); got != nil {
		t.Fatal(got)
	}
}
func TestMergeFilteredResultsNoops(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}})
	for name, args := range map[string]map[string]any{"missing": {}, "wrong requests": {"requests": "x"}, "empty": {"requests": []any{}}, "wrong first": {"requests": []any{"x"}}, "no metadata": {"requests": []any{map[string]any{}}}} {
		t.Run(name, func(t *testing.T) {
			result := map[string]any{"results": []any{}}
			p.MergeFilteredResults("fs_read", args, result)
			if len(result) != 1 {
				t.Fatalf("%v", result)
			}
		})
	}
}
func TestFilterPaths(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "fs_list", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}}, config.PermissionRule{Tool: "fs_list", PermissionPattern: config.PermissionPattern{Pattern: "filter", Effect: "deny-filter"}}, config.PermissionRule{Tool: "fs_list", PermissionPattern: config.PermissionPattern{Pattern: "strict", Effect: "deny"}})
	a, d, s := p.FilterPaths("fs_list", []string{"ok", "filter"})
	if !reflect.DeepEqual(a, []string{"ok"}) || len(d) != 1 || s != nil {
		t.Fatalf("%v %v %v", a, d, s)
	}
	a, d, s = p.FilterPaths("fs_list", []string{"ok", "strict", "filter"})
	if a != nil || s == nil || s.Resource != "strict" {
		t.Fatalf("%v %v %v", a, d, s)
	}
}
func TestHasFilterRules(t *testing.T) {
	var nilPolicy *Policy
	if nilPolicy.HasFilterRules() {
		t.Fatal("nil")
	}
	if mustCompile(t, config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}}).HasFilterRules() {
		t.Fatal("allow")
	}
	if !mustCompile(t, config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "deny-filter"}}).HasFilterRules() {
		t.Fatal("filter")
	}
}
func TestAuthorizeExecPaths(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "fs_*", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}}, config.PermissionRule{Tool: "fs_edit", PermissionPattern: config.PermissionPattern{Pattern: "edit", Effect: "deny-filter"}}, config.PermissionRule{Tool: "fs_del", PermissionPattern: config.PermissionPattern{Pattern: "delete", Effect: "deny"}}, config.PermissionRule{Tool: "fs_write", PermissionPattern: config.PermissionPattern{Pattern: "write", Effect: "deny"}})
	d, s := p.AuthorizeExecPaths([]string{"ok", "edit"})
	if s || len(d) != 1 || d[0].Tool != "exec" {
		t.Fatalf("%v %v", d, s)
	}
	d, s = p.AuthorizeExecPaths([]string{"delete", "write"})
	if !s || len(d) != 2 {
		t.Fatalf("%v %v", d, s)
	}
	// An exec-only policy leaves filesystem tools unrestricted, so exec-made
	// changes are not blocked by an unrelated selector.
	execOnly := mustCompile(t, config.PermissionRule{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: ".*", Effect: "allow"}})
	d, s = execOnly.AuthorizeExecPaths([]string{"x"})
	if s || len(d) != 0 {
		t.Fatalf("exec-only policy blocked exec changes: %v %v", d, s)
	}

	unmatched := mustCompile(t, config.PermissionRule{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: ".*", Effect: "allow"}}, config.PermissionRule{Tool: "fs_del", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "deny"}})
	d, s = unmatched.AuthorizeExecPaths([]string{"x"})
	if !s || len(d) != 1 {
		t.Fatal("configured filesystem fallback must deny exec changes")
	}
}
func TestDenial(t *testing.T) {
	d := Decision{Tool: "fs_write", Resource: ".env", Rule: config.PermissionRule{Pattern: ".env*", Effect: "deny"}}
	got := Denial(d, "batch withheld")
	msg := got["error"].(string)
	for _, part := range []string{"fs_write", ".env", ".env*", "batch withheld", "change the policy"} {
		if !strings.Contains(msg, part) {
			t.Errorf("missing %q: %s", part, msg)
		}
	}
	if fmt.Sprint(got["status"]) != "error" || got["permission"] != "denied" {
		t.Fatal(got)
	}
}
func TestIndependentPolicies(t *testing.T) {
	shared := config.Permissions{
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: "**", Effect: "allow"}}},
	}
	deny := config.Permissions{
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: ".env", Effect: "deny"}}},
	}
	allow := config.Permissions{
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: ".env", Effect: "allow"}}},
	}
	a, _ := Compile(shared, &deny)
	b, _ := Compile(shared, &allow)
	if a.Authorize("fs_read", ".env").Allowed || !b.Authorize("fs_read", ".env").Allowed {
		t.Fatal("policies interfere")
	}
}

func TestEmptyPolicyIsUnrestricted(t *testing.T) {
	project := testPermissions([]config.PermissionRule{{
		Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: "^allowed$", Effect: config.PermissionAllow},
	}})
	empty := config.Permissions{}
	policies := map[string]*Policy{}
	var nilPolicy *Policy
	policies["nil policy"] = nilPolicy
	policies["empty policy"] = mustCompile(t)
	var err error
	policies["empty agent override"], err = Compile(project, &empty)
	if err != nil {
		t.Fatal(err)
	}
	for name, policy := range policies {
		t.Run(name, func(t *testing.T) {
			for _, script := range []string{"echo ok", "echo x | cat >result", "if true; then echo yes; fi &"} {
				args := map[string]any{"requests": []any{map[string]any{"script": script}}}
				if got := policy.GuardToolCall("exec", args); got != nil {
					t.Fatalf("empty policy denied %q: %v", script, got)
				}
				if !policy.Authorize("exec", script).Allowed {
					t.Fatalf("empty policy authorization denied %q", script)
				}
			}
			for _, tool := range []string{"fs_read", "fs_write", "fs_del"} {
				if got := policy.GuardToolCall(tool, map[string]any{"requests": []any{map[string]any{"path": ".env"}}}); got != nil {
					t.Fatalf("empty policy denied %s: %v", tool, got)
				}
			}
		})
	}
}

func TestGuardToolCallFeaturesOnly(t *testing.T) {
	p, err := Compile(config.Permissions{"exec": {Features: config.ExecFeatures{AllowPipelines: false}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"requests": []any{map[string]any{"script": "echo x | cat"}}}
	if got := p.GuardToolCall("exec", args); got == nil || got["permission"] != "denied" {
		t.Fatalf("feature-only callback result = %v", got)
	}
	args = map[string]any{"requests": []any{map[string]any{"script": "echo x"}}}
	if got := p.GuardToolCall("exec", args); got != nil {
		t.Fatal(got)
	}
}

func TestSelectorPrecedence(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: ".*", Effect: "allow"}},
		config.PermissionRule{Tool: "*", PermissionPattern: config.PermissionPattern{Pattern: ".*", Effect: "deny-filter"}},
	)
	for range 100 {
		d := p.Authorize("exec", "echo ok")
		if !d.Allowed || d.Filter || d.Rule.Tool != "exec" {
			t.Fatalf("exec must override wildcard: %+v", d)
		}
	}
	p = mustCompile(t,
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "deny-filter"}},
		config.PermissionRule{Tool: "fs_ro", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_*", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "deny"}},
	)
	for range 100 {
		d := p.Authorize("fs_read", "file")
		if d.Allowed || d.Filter || d.Rule.Tool != "fs_*" {
			t.Fatalf("strict deny must win within specificity: %+v", d)
		}
	}
	p = mustCompile(t,
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_ro", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "deny-filter"}},
	)
	for range 100 {
		if d := p.Authorize("fs_read", "file"); !d.Allowed || d.Rule.Tool != "fs_read" {
			t.Fatalf("exact selector must override fs_ro: %+v", d)
		}
	}
}

func TestFilesystemRWSelectors(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "fs_ro", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_rw", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "deny"}},
	)
	if !p.Authorize("fs_read", "file").Allowed || p.Authorize("fs_write", "file").Allowed || !p.Authorize("exec", "echo ok").Allowed {
		t.Fatal("fs_ro/fs_rw selectors applied outside their tools")
	}
}

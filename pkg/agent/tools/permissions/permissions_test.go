package permissions

import (
	"fmt"
	"github.com/verdverm/veg/pkg/agent/config"
	"reflect"
	"strings"
	"testing"
)

func mustCompile(t *testing.T, rules ...config.PermissionRule) *Policy {
	t.Helper()
	p, e := Compile(rules, nil)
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
		{"selector", config.PermissionRule{Tool: "bogus", Pattern: "*", Effect: "allow"}, "selector"},
		{"effect", config.PermissionRule{Tool: "fs_read", Pattern: "*", Effect: "ask"}, "effect"},
		{"glob", config.PermissionRule{Tool: "fs_read", Pattern: "[", Effect: "allow"}, "glob"},
		{"regexp", config.PermissionRule{Tool: "exec", Pattern: "[", Effect: "allow"}, "regexp"},
		{"wildcard pattern", config.PermissionRule{Tool: "*", Pattern: "[", Effect: "allow"}, "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, e := Compile([]config.PermissionRule{tc.rule}, nil)
			if e == nil || !strings.Contains(e.Error(), tc.contains) {
				t.Fatalf("error = %v", e)
			}
		})
	}
}
func TestCompileCopiesInputAndNormalizesDeny(t *testing.T) {
	project := make([]config.PermissionRule, 1, 4)
	project[0] = config.PermissionRule{Tool: "fs_read", Pattern: "**", Effect: "allow"}
	agent := []config.PermissionRule{{Tool: "fs_read", Pattern: ".env", Effect: "deny"}}
	p, e := Compile(project, agent)
	if e != nil {
		t.Fatal(e)
	}
	project = append(project, config.PermissionRule{Tool: "fs_read", Pattern: "**", Effect: "allow"})
	if len(p.rules) != 2 {
		t.Fatal("compiled policy aliases caller storage")
	}
	d := p.Authorize("fs_read", ".env")
	if d.Allowed || d.Filter || d.Rule.Effect != "deny" {
		t.Fatalf("decision = %+v", d)
	}
}
func TestAuthorize(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "fs_*", Pattern: "**", Effect: "deny-strict"}, config.PermissionRule{Tool: "fs_read", Pattern: "docs/**", Effect: "allow"}, config.PermissionRule{Tool: "fs_read", Pattern: "docs/private/**", Effect: "deny-filter"}, config.PermissionRule{Tool: "exec", Pattern: `^(go test|git diff)`, Effect: "allow"}, config.PermissionRule{Tool: "exec", Pattern: `(?m)^printf`, Effect: "allow"}, config.PermissionRule{Tool: "*", Pattern: "(?s).*", Effect: "deny"})
	for _, tc := range []struct {
		name, tool, path string
		allow, filter    bool
	}{{"normalized allow", "fs_read", "./docs/a.md", true, false}, {"nested glob", "fs_read", "docs/a/b.md", true, false}, {"last match filter", "fs_read", "docs/private/a", false, true}, {"strict", "fs_write", "docs/a.md", false, false}, {"exec anchor denied by later catchall", "exec", "go test ./...", false, false}, {"exec multiline denied by later catchall", "exec", "echo x\nprintf y", false, false}, {"exec glob is regexp", "exec", "go test *", false, false}} {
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
func TestWildcardRegexpDoesNotBecomeGlob(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "*", Pattern: "(?s).*", Effect: "deny"})
	if p.Authorize("exec", "echo x").Allowed {
		t.Fatal("regexp should match exec")
	}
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
	p := mustCompile(t, config.PermissionRule{Tool: "fs_*", Pattern: "**", Effect: "allow"}, config.PermissionRule{Tool: "exec", Pattern: "(?s).*", Effect: "allow"}, config.PermissionRule{Tool: "fs_grep", Pattern: "secret/**", Effect: "deny"}, config.PermissionRule{Tool: "fs_glob", Pattern: "secret/**", Effect: "deny"})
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
	p := mustCompile(t, config.PermissionRule{Tool: "fs_*", Pattern: "**", Effect: "allow"})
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
	p := mustCompile(t, config.PermissionRule{Tool: "fs_read", Pattern: "**", Effect: "allow"}, config.PermissionRule{Tool: "fs_read", Pattern: "strict", Effect: "deny-strict"}, config.PermissionRule{Tool: "fs_read", Pattern: "filter", Effect: "deny-filter"})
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
	p := mustCompile(t, config.PermissionRule{Tool: "fs_read", Pattern: "**", Effect: "allow"}, config.PermissionRule{Tool: "fs_read", Pattern: ".env*", Effect: "deny-filter"})
	args := map[string]any{"requests": []any{map[string]any{"path": ".env"}, map[string]any{"path": "ok"}}}
	if got := p.GuardToolCall("fs_read", args); got != nil {
		t.Fatal(got)
	}
	result := map[string]any{"results": []any{map[string]any{"index": 0, "path": "ok"}, "not-a-map"}}
	p.MergeFilteredResults("fs_read", args, result)
	items := result["results"].([]any)
	if len(items) != 3 || items[0].(map[string]any)["index"] != 1 || result["deniedCount"] != 1 || result["allowedCount"] != 2 {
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
	p := mustCompile(t, config.PermissionRule{Tool: "fs_read", Pattern: "**", Effect: "allow"})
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
	p := mustCompile(t, config.PermissionRule{Tool: "fs_list", Pattern: "**", Effect: "allow"}, config.PermissionRule{Tool: "fs_list", Pattern: "filter", Effect: "deny-filter"}, config.PermissionRule{Tool: "fs_list", Pattern: "strict", Effect: "deny"})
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
	if mustCompile(t, config.PermissionRule{Tool: "fs_read", Pattern: "**", Effect: "allow"}).HasFilterRules() {
		t.Fatal("allow")
	}
	if !mustCompile(t, config.PermissionRule{Tool: "fs_read", Pattern: "**", Effect: "deny-filter"}).HasFilterRules() {
		t.Fatal("filter")
	}
}
func TestAuthorizeExecPaths(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "fs_*", Pattern: "**", Effect: "allow"}, config.PermissionRule{Tool: "fs_edit", Pattern: "edit", Effect: "deny-filter"}, config.PermissionRule{Tool: "fs_del", Pattern: "delete", Effect: "deny"}, config.PermissionRule{Tool: "fs_write", Pattern: "write", Effect: "deny"})
	d, s := p.AuthorizeExecPaths([]string{"ok", "edit"})
	if s || len(d) != 1 || d[0].Tool != "exec" {
		t.Fatalf("%v %v", d, s)
	}
	d, s = p.AuthorizeExecPaths([]string{"delete", "write"})
	if !s || len(d) != 2 {
		t.Fatalf("%v %v", d, s)
	}
	unmatched := mustCompile(t, config.PermissionRule{Tool: "exec", Pattern: ".*", Effect: "allow"})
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
	shared := []config.PermissionRule{{Tool: "fs_read", Pattern: "**", Effect: "allow"}}
	a, _ := Compile(shared, []config.PermissionRule{{Tool: "fs_read", Pattern: ".env", Effect: "deny"}})
	b, _ := Compile(shared, []config.PermissionRule{{Tool: "fs_read", Pattern: ".env", Effect: "allow"}})
	if a.Authorize("fs_read", ".env").Allowed || !b.Authorize("fs_read", ".env").Allowed {
		t.Fatal("policies interfere")
	}
}

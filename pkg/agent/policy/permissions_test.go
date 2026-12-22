package policy

import (
	"encoding/json"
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

// mustCompile compiles a policy from permission rules only.
func mustCompile(t *testing.T, rules ...config.PermissionRule) *Policy {
	t.Helper()
	p, err := Compile(config.Policy{Permissions: testPermissions(rules)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// compilePerms compiles an already-built permissions map.
func compilePerms(t *testing.T, perms config.Permissions) *Policy {
	t.Helper()
	p, err := Compile(config.Policy{Permissions: perms}, nil)
	if err != nil {
		t.Fatal(err)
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
			_, e := Compile(config.Policy{Permissions: testPermissions([]config.PermissionRule{tc.rule})}, nil)
			if e == nil || !strings.Contains(e.Error(), tc.contains) {
				t.Fatalf("error = %v", e)
			}
		})
	}
}

func TestCompileAgentOverrideAndNormalizesDeny(t *testing.T) {
	project := config.Policy{Permissions: config.Permissions{
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: "**", Effect: "allow"}}},
	}}
	agent := config.Policy{Permissions: config.Permissions{
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: ".env", Effect: "deny"}}},
	}}
	p, err := Compile(config.ResolvePolicy(project, &agent), nil)
	if err != nil {
		t.Fatal(err)
	}
	project.Permissions["fs_read"] = config.ToolPermissions{Patterns: []config.PermissionPattern{{Pattern: "changed", Effect: "allow"}}}
	if len(p.permissions.selectors["fs_read"].rules) != 1 {
		t.Fatal("compiled policy aliases caller storage")
	}
	d := p.Authorize("fs_read", ".env")
	if d.Kind != Deny || d.Rule.Effect != config.PermissionDenyStrict {
		t.Fatalf("verdict = %+v", d)
	}
}

func TestCompileUsesProjectDefaults(t *testing.T) {
	project := config.Policy{Permissions: config.Permissions{
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: "docs/**", Effect: "allow"}}},
	}}
	p, err := Compile(project, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !permissive(p.Authorize("fs_read", "docs/a.md")) {
		t.Fatal("project defaults were not used")
	}
	if permissive(p.Authorize("fs_read", ".env")) {
		t.Fatal("unmatched resource was allowed")
	}

	// An explicit empty agent policy replaces the project defaults.
	empty := config.Policy{}
	p, err = Compile(config.ResolvePolicy(project, &empty), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !permissive(p.Authorize("fs_read", ".env")) {
		t.Fatal("explicit empty agent permissions did not replace defaults")
	}
}

func TestAuthorize(t *testing.T) {
	permissions := testPermissions([]config.PermissionRule{
		{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "docs/**", Effect: "allow"}},
		{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "docs/private/**", Effect: "deny-filter"}},
		{Tool: "fs_write", PermissionPattern: config.PermissionPattern{Pattern: ".env", Effect: "deny"}},
		{Tool: "fs_*", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: `^(go test|git diff)`, Effect: "allow"}},
		{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: `(?m)^printf`, Effect: "allow"}},
		{Tool: "*", PermissionPattern: config.PermissionPattern{Pattern: "(?s).*", Effect: "allow"}},
	})
	permissions["exec"] = config.ToolPermissions{
		Patterns: permissions["exec"].Patterns,
		Features: config.ExecFeatures{AllowSequences: true},
	}
	p := compilePerms(t, permissions)
	for _, tc := range []struct {
		name, tool, path string
		allow, filter    bool
	}{
		{"normalized allow", "fs_read", "./docs/a.md", true, false},
		{"nested glob", "fs_read", "docs/a/b.md", true, false},
		{"last match filter", "fs_read", "docs/private/a", false, true},
		{"strict", "fs_write", ".env", false, false},
		{"exec regexp allow", "exec", "go test ./...", true, false},
		{"exec multiline allow", "exec", "echo x\nprintf y", true, false},
		{"exec anchored regexp", "exec", "go test *", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := p.Authorize(tc.tool, tc.path)
			if permissive(d) != tc.allow || filtered(d) != tc.filter {
				t.Fatalf("%+v", d)
			}
		})
	}
	empty := mustCompile(t)
	if !permissive(empty.Authorize("fs_read", "")) {
		t.Fatal("empty policy")
	}
	if !permissive(p.Authorize("unknown", "x")) {
		t.Fatal("unsupported tool")
	}
	for _, path := range []string{"", "bad\x00path"} {
		d := p.Authorize("fs_read", path)
		if permissive(d) || d.Rule.Pattern != "<malformed resource>" {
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
	if d.Kind != Deny || d.Rule.Pattern != "docs/private/**" {
		t.Fatalf("later allow reopened first deny: %+v", d)
	}
	if !permissive(p.Authorize("fs_read", "docs/public/readme.md")) {
		t.Fatal("non-matching deny blocked allow")
	}
}

func TestWildcardRegexpDoesNotBecomeGlob(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "*", PermissionPattern: config.PermissionPattern{Pattern: "(?s).*", Effect: "deny"}})
	if permissive(p.Authorize("exec", "echo x")) {
		t.Fatal("regexp should match exec")
	}
	// "(?s).*" is a regexp for exec only; as a glob it matches nothing, so the
	// filesystem path falls through to the unmatched default.
	d := p.Authorize("fs_read", "x")
	if permissive(d) || d.Rule.Pattern != "<unmatched>" {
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

func TestCheckToolCallResources(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "fs_*", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		config.PermissionRule{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: "(?s).*", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_grep", PermissionPattern: config.PermissionPattern{Pattern: "secret/**", Effect: "deny"}},
		config.PermissionRule{Tool: "fs_glob", PermissionPattern: config.PermissionPattern{Pattern: "secret/**", Effect: "deny"}},
	)
	for _, tc := range []struct{ tool, field, value string }{
		{"fs_grep", "path", "src"},
		{"fs_glob", "glob", "src/**"},
	} {
		args := map[string]any{"requests": []any{map[string]any{tc.field: tc.value, "regexp": "x"}}}
		if v, _ := p.CheckToolCall(tc.tool, args, Usage{}); v.Kind != Allow {
			t.Fatalf("%s: %+v", tc.tool, v)
		}
	}
	v, _ := p.CheckToolCall("fs_grep", map[string]any{"requests": []any{map[string]any{"path": "secret", "glob": "**"}}}, Usage{})
	if v.Kind != Deny || v.Resource != "secret" {
		t.Fatalf("grep glob authorized instead of path: %+v", v)
	}
	v, _ = p.CheckToolCall("fs_glob", map[string]any{"requests": []any{map[string]any{"glob": "secret/**"}}}, Usage{})
	if v.Kind != Deny {
		t.Fatalf("glob expression not authorized: %+v", v)
	}
	if v, _ := p.CheckToolCall("exec", map[string]any{"requests": []any{map[string]any{"script": "echo ok"}}}, Usage{}); v.Kind != Allow {
		t.Fatalf("allowed exec rejected: %+v", v)
	}
}

func TestCheckToolCallMalformed(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "fs_*", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}})
	for name, args := range map[string]map[string]any{
		"missing":        {},
		"wrong requests": {"requests": "x"},
		"wrong item":     {"requests": []any{"x"}},
		"missing path":   {"requests": []any{map[string]any{}}},
		"nonstring path": {"requests": []any{map[string]any{"path": 1}}},
	} {
		t.Run(name, func(t *testing.T) {
			v, _ := p.CheckToolCall("fs_read", args, Usage{})
			if v.Kind != Deny || v.Scope != "permission" || !strings.Contains(v.Detail, "malformed") {
				t.Fatalf("%+v", v)
			}
		})
	}
}

func TestCheckToolCallPrecedence(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "strict", Effect: "deny-strict"}},
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "filter", Effect: "deny-filter"}},
	)
	args := map[string]any{"requests": []any{map[string]any{"path": "filter"}, map[string]any{"path": "strict"}, map[string]any{"path": "ok"}}}
	v, evalPlan := p.CheckToolCall("fs_read", args, Usage{})
	if v.Kind != Deny || v.Resource != "strict" || evalPlan == nil || !evalPlan.WholeBatchDenied() {
		t.Fatalf("verdict=%+v plan=%+v", v, evalPlan)
	}
	if len(args["requests"].([]any)) != 3 {
		t.Fatal("strict rejection mutated batch")
	}
}

// A denial is one shape whether it came from the hook or from a tool's own
// pre-execution filter: status "denied", never a generic "error".
func TestFilteredDeniedItemsCarryDeniedStatus(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: ".env*", Effect: "deny-filter"}},
	)
	args := map[string]any{"requests": []any{map[string]any{"path": ".env"}}}
	_, plan := p.CheckToolCall("fs_read", args, Usage{})
	result := map[string]any{}
	ApplyBatchPlan("fs_read", args, result, plan)
	items := result["results"].([]any)
	denied := items[0].(map[string]any)
	if denied["status"] != "denied" {
		t.Fatalf("denied item status = %v, want denied: %#v", denied["status"], denied)
	}
	if denied["permission"] != "denied" {
		t.Fatalf("denied item permission = %v: %#v", denied["permission"], denied)
	}
}

func TestCheckToolCallFilteringAndMerge(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: ".env*", Effect: "deny-filter"}},
	)
	args := map[string]any{"requests": []any{map[string]any{"path": ".env"}, map[string]any{"path": "ok"}}}
	v, plan := p.CheckToolCall("fs_read", args, Usage{})
	if v.Kind != Allow {
		t.Fatalf("filtered batch rejected: %+v", v)
	}
	if plan == nil || len(plan.Denied) != 1 || len(plan.Kept) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	// Nothing mutates until the caller applies the plan.
	if len(args["requests"].([]any)) != 2 {
		t.Fatal("check mutated args")
	}
	result := map[string]any{"results": []any{map[string]any{"index": 0, "path": "ok"}}}
	ApplyBatchPlan("fs_read", args, result, plan)
	p.MergeFilteredResults("fs_read", args, result)
	items := result["results"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["index"] != 0 || items[1].(map[string]any)["index"] != 1 || result["deniedCount"] != 1 || result["allowedCount"] != 1 {
		t.Fatalf("%#v", result)
	}

	// A batch where everything is filtered out yields an empty kept set.
	all := map[string]any{"requests": []any{map[string]any{"path": ".env"}}}
	v, plan = p.CheckToolCall("fs_read", all, Usage{})
	if v.Kind != Allow || plan == nil || len(plan.Kept) != 0 || len(plan.Denied) != 1 {
		t.Fatalf("verdict=%+v plan=%+v", v, plan)
	}
	allResult := map[string]any{}
	ApplyBatchPlan("fs_read", all, allResult, plan)
	if allResult["permission"] != "filtered" || allResult["deniedCount"] != 1 || allResult["allowedCount"] != 0 {
		t.Fatalf("%#v", allResult)
	}

	clean := map[string]any{"requests": []any{map[string]any{"path": "ok"}}}
	v, plan = p.CheckToolCall("fs_read", clean, Usage{})
	if v.Kind != Allow || plan.NeedsApply() {
		t.Fatalf("clean batch flagged: verdict=%+v plan=%+v", v, plan)
	}
}

// The filtered-batch state rides in the args map, which means it has to
// survive ADK handing the args back. If any layer round-trips them through
// JSON, the denied requests must still come back.
func TestFilteredResultsSurviveArgsRoundTrip(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: ".env*", Effect: "deny-filter"}},
	)
	args := map[string]any{"requests": []any{map[string]any{"path": ".env"}, map[string]any{"path": "ok"}}}
	_, plan := p.CheckToolCall("fs_read", args, Usage{})
	ApplyBatchPlan("fs_read", args, nil, plan)

	// Round-trip args through JSON, the way a tool call would be re-decoded.
	encoded, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	var roundTripped map[string]any
	if err := json.Unmarshal(encoded, &roundTripped); err != nil {
		t.Fatal(err)
	}

	result := map[string]any{"results": []any{map[string]any{"index": 0, "path": "ok"}}}
	p.MergeFilteredResults("fs_read", roundTripped, result)
	items, _ := result["results"].([]any)
	if len(items) != 2 {
		t.Fatalf("denied request lost after an args round-trip: %#v", result)
	}
	if result["deniedCount"] != 1 {
		t.Fatalf("deniedCount = %v", result["deniedCount"])
	}
}

func TestMergeFilteredResultsNoops(t *testing.T) {
	p := mustCompile(t, config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}})
	for name, args := range map[string]map[string]any{
		"missing":        {},
		"wrong requests": {"requests": "x"},
		"empty":          {"requests": []any{}},
		"wrong first":    {"requests": []any{"x"}},
		"no metadata":    {"requests": []any{map[string]any{}}},
	} {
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
	p := mustCompile(t,
		config.PermissionRule{Tool: "fs_list", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_list", PermissionPattern: config.PermissionPattern{Pattern: "filter", Effect: "deny-filter"}},
		config.PermissionRule{Tool: "fs_list", PermissionPattern: config.PermissionPattern{Pattern: "strict", Effect: "deny"}},
	)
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
	if mustCompile(t, config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}}).HasFilterRules() {
		t.Fatal("allow")
	}
	if !mustCompile(t, config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "deny-filter"}}).HasFilterRules() {
		t.Fatal("filter")
	}
}

func TestAuthorizeExecPaths(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "fs_*", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_edit", PermissionPattern: config.PermissionPattern{Pattern: "edit", Effect: "deny-filter"}},
		config.PermissionRule{Tool: "fs_del", PermissionPattern: config.PermissionPattern{Pattern: "delete", Effect: "deny"}},
		config.PermissionRule{Tool: "fs_write", PermissionPattern: config.PermissionPattern{Pattern: "write", Effect: "deny"}},
	)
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

	unmatched := mustCompile(t,
		config.PermissionRule{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: ".*", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_del", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "deny"}},
	)
	d, s = unmatched.AuthorizeExecPaths([]string{"x"})
	if !s || len(d) != 1 {
		t.Fatal("configured filesystem fallback must deny exec changes")
	}
}

func TestDenialMessage(t *testing.T) {
	v := Verdict{Kind: Deny, Tool: "fs_write", Resource: ".env", Rule: config.PermissionRule{Pattern: ".env*", Effect: "deny"}}
	msg := DenialMessage(v, "batch withheld")
	for _, part := range []string{"fs_write", ".env", ".env*", "batch withheld", "change the policy"} {
		if !strings.Contains(msg, part) {
			t.Errorf("missing %q: %s", part, msg)
		}
	}
}

func TestIndependentPolicies(t *testing.T) {
	shared := config.Permissions{
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: "**", Effect: "allow"}}},
	}
	deny := config.Policy{Permissions: config.Permissions{
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: ".env", Effect: "deny"}}},
	}}
	allow := config.Policy{Permissions: config.Permissions{
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: ".env", Effect: "allow"}}},
	}}
	base := config.Policy{Permissions: shared}
	a, _ := Compile(config.ResolvePolicy(base, &deny), nil)
	b, _ := Compile(config.ResolvePolicy(base, &allow), nil)
	if permissive(a.Authorize("fs_read", ".env")) || !permissive(b.Authorize("fs_read", ".env")) {
		t.Fatal("policies interfere")
	}
}

func TestEmptyPolicyIsUnrestricted(t *testing.T) {
	project := config.Policy{Permissions: testPermissions([]config.PermissionRule{{
		Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: "^allowed$", Effect: config.PermissionAllow},
	}})}
	empty := config.Policy{}
	policies := map[string]*Policy{
		"empty policy":         mustCompile(t),
		"empty agent override": compilePerms(t, config.ResolvePolicy(project, &empty).Permissions),
	}
	for name, policy := range policies {
		t.Run(name, func(t *testing.T) {
			for _, script := range []string{"echo ok", "echo x | cat >result", "if true; then echo yes; fi &"} {
				args := map[string]any{"requests": []any{map[string]any{"script": script}}}
				if v, _ := policy.CheckToolCall("exec", args, Usage{}); v.Kind != Allow {
					t.Fatalf("empty policy denied %q: %+v", script, v)
				}
				if !permissive(policy.Authorize("exec", script)) {
					t.Fatalf("empty policy authorization denied %q", script)
				}
			}
			for _, tool := range []string{"fs_read", "fs_write", "fs_del"} {
				v, _ := policy.CheckToolCall(tool, map[string]any{"requests": []any{map[string]any{"path": ".env"}}}, Usage{})
				if v.Kind != Allow {
					t.Fatalf("empty policy denied %s: %+v", tool, v)
				}
			}
		})
	}
}

func TestCheckToolCallFeaturesOnly(t *testing.T) {
	p := compilePerms(t, config.Permissions{"exec": {Features: config.ExecFeatures{AllowPipelines: false}}})
	args := map[string]any{"requests": []any{map[string]any{"script": "echo x | cat"}}}
	if v, _ := p.CheckToolCall("exec", args, Usage{}); v.Kind != Deny || v.Scope != "permission" {
		t.Fatalf("feature-only verdict = %+v", v)
	}
	args = map[string]any{"requests": []any{map[string]any{"script": "echo x"}}}
	if v, _ := p.CheckToolCall("exec", args, Usage{}); v.Kind != Allow {
		t.Fatalf("plain script rejected: %+v", v)
	}
}

func TestSelectorPrecedence(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "exec", PermissionPattern: config.PermissionPattern{Pattern: ".*", Effect: "allow"}},
		config.PermissionRule{Tool: "*", PermissionPattern: config.PermissionPattern{Pattern: ".*", Effect: "deny-filter"}},
	)
	for range 100 {
		d := p.Authorize("exec", "echo ok")
		if !permissive(d) || d.Rule.Tool != "exec" {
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
		if permissive(d) || d.Rule.Tool != "fs_*" {
			t.Fatalf("strict deny must win within specificity: %+v", d)
		}
	}
	p = mustCompile(t,
		config.PermissionRule{Tool: "fs_read", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_ro", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "deny-filter"}},
	)
	for range 100 {
		if d := p.Authorize("fs_read", "file"); !permissive(d) || d.Rule.Tool != "fs_read" {
			t.Fatalf("exact selector must override fs_ro: %+v", d)
		}
	}
}

func TestFilesystemRWSelectors(t *testing.T) {
	p := mustCompile(t,
		config.PermissionRule{Tool: "fs_ro", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "allow"}},
		config.PermissionRule{Tool: "fs_rw", PermissionPattern: config.PermissionPattern{Pattern: "**", Effect: "deny"}},
	)
	if !permissive(p.Authorize("fs_read", "file")) || permissive(p.Authorize("fs_write", "file")) || !permissive(p.Authorize("exec", "echo ok")) {
		t.Fatal("fs_ro/fs_rw selectors applied outside their tools")
	}
}

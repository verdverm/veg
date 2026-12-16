package config

import (
	"encoding/json"
	"testing"
)

// The flat selector maps are decoded by hand and encoded by hand. If the
// encoder drops a field the decoder accepts, a policy round-trips to a
// different policy: a configured limit silently disappears.
func TestToolLimitConfigRoundTrip(t *testing.T) {
	max, batch, calls := 10500, 10, 3
	in := ToolLimitConfig{
		Limits: UnitLimits{MaxOutputTokens: &max, MaxBatchSize: &batch, MaxToolCalls: &calls},
		Rules: map[string]ToolLimitRule{
			"fs_read": {MaxOutputTokens: &max},
			"exec":    {MaxBatchSize: &batch},
		},
	}
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out ToolLimitConfig
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if out.Limits.MaxOutputTokens == nil || *out.Limits.MaxOutputTokens != max {
		t.Fatalf("maxOutputTokens lost: %s", data)
	}
	if out.Limits.MaxBatchSize == nil || *out.Limits.MaxBatchSize != batch {
		t.Fatalf("maxBatchSize lost: %s", data)
	}
	if out.Limits.MaxToolCalls == nil || *out.Limits.MaxToolCalls != calls {
		t.Fatalf("maxToolCalls lost: %s", data)
	}
	if len(out.Rules) != 2 {
		t.Fatalf("rules lost: %s", data)
	}
	if r := out.Rules["fs_read"]; r.MaxOutputTokens == nil || *r.MaxOutputTokens != max {
		t.Fatalf("rule lost: %s", data)
	}
}

// The tools rules map is flat: a selector named like a limit field would be
// unrepresentable, and must be rejected rather than silently reinterpreted as
// the tool-level limit.
func TestToolLimitConfigFlatNameCollision(t *testing.T) {
	var out ToolLimitConfig
	if err := json.Unmarshal([]byte(`{"maxOutputTokens": 100}`), &out); err != nil {
		t.Fatal(err)
	}
	if out.Limits.MaxOutputTokens == nil || *out.Limits.MaxOutputTokens != 100 {
		t.Fatalf("tool limit not decoded: %+v", out)
	}
	if _, ok := out.Rules["maxOutputTokens"]; ok {
		t.Fatalf("limit field also stored as a selector: %+v", out.Rules)
	}
}

func TestToolGuidanceConfigRoundTrip(t *testing.T) {
	in := ToolGuidanceConfig{
		Guidance: UnitGuidance{MaxOutputTokens: "smaller", MaxBatchSize: "fewer", MaxToolCalls: "stop"},
		Rules:    map[string]ToolGuidanceRule{"fs_read": {MaxOutputTokens: "page it"}},
	}
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out ToolGuidanceConfig
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if out.Guidance != in.Guidance {
		t.Fatalf("guidance lost: %s", data)
	}
	if out.Rules["fs_read"].MaxOutputTokens != "page it" {
		t.Fatalf("rule lost: %s", data)
	}
}

// OrderedToolSelectors drives limits and guidance precedence. The exact tool
// must come last (most specific), and fs_ro / fs_rw must be seeded only for
// the matching family.
func TestOrderedToolSelectorsPrecedence(t *testing.T) {
	rules := map[string]any{"*": 1, "fs_*": 1, "fs_ro": 1, "fs_rw": 1, "fs_read": 1, "fs_write": 1, "exec": 1}
	got := OrderedToolSelectors("fs_read", rules)
	want := []string{"*", "fs_*", "fs_ro", "fs_read"}
	if len(got) != len(want) {
		t.Fatalf("fs_read order = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("fs_read order = %v, want %v", got, want)
		}
	}
	got = OrderedToolSelectors("fs_write", rules)
	for _, name := range got {
		if name == "fs_ro" {
			t.Fatalf("fs_write got the read-only selector: %v", got)
		}
	}
	got = OrderedToolSelectors("exec", rules)
	if len(got) != 2 || got[0] != "*" || got[1] != "exec" {
		t.Fatalf("exec order = %v", got)
	}
	// A tool name that is a prefix of "fs_" but shorter must not get fs_*.
	got = OrderedToolSelectors("fs", rules)
	if len(got) != 1 {
		t.Fatalf("short name got wildcard selectors: %v", got)
	}
}

// A negative limit below -1 is a config error; -1 means disabled and 0 means
// zero allowed. Confusing 0 with unset would turn a real cap into no cap.
func TestValidateLimitsBoundaries(t *testing.T) {
	neg2, neg1, zero := -2, -1, 0
	if err := ValidateLimits(Limits{Session: SessionLimits{MaxTurns: &neg2}}); err == nil {
		t.Fatal("-2 was accepted")
	}
	if err := ValidateLimits(Limits{Session: SessionLimits{MaxTurns: &neg1}}); err != nil {
		t.Fatalf("-1 (disabled) was rejected: %v", err)
	}
	if err := ValidateLimits(Limits{Session: SessionLimits{MaxTurns: &zero}}); err != nil {
		t.Fatalf("0 was rejected: %v", err)
	}
}

// ResolvePolicy: an agent policy replaces the project policy entirely, but the
// built-in limit defaults must still be merged underneath, or a task that
// sets only limits loses all defaults.
func TestResolvePolicyAgentReplacesProject(t *testing.T) {
	project := Policy{Permissions: Permissions{"fs_*": {Patterns: []PermissionPattern{{Pattern: "**", Effect: PermissionAllow}}}}}
	agent := &Policy{Guidance: Guidance{}}
	got := ResolvePolicy(project, agent)
	if len(got.Permissions) != 0 {
		t.Fatalf("agent policy did not replace the project policy: %+v", got.Permissions)
	}
	if got.Limits.Step.MaxToolCalls == nil || *got.Limits.Step.MaxToolCalls != 10 {
		t.Fatalf("default limits were not merged: %+v", got.Limits)
	}
}

// MergeLimits must not alias the base rules map: mutating the merged result
// would mutate the project default it came from.
func TestMergeLimitsDoesNotAliasRules(t *testing.T) {
	max := 5
	base := Limits{Tools: ToolLimitConfig{Rules: map[string]ToolLimitRule{"fs_read": {MaxOutputTokens: &max}}}}
	merged := MergeLimits(base, Limits{Tools: ToolLimitConfig{Rules: map[string]ToolLimitRule{"fs_read": {}}}})
	merged.Tools.Rules["fs_read"] = ToolLimitRule{}
	if base.Tools.Rules["fs_read"].MaxOutputTokens == nil {
		t.Fatal("merged rules map aliases the base map")
	}
}

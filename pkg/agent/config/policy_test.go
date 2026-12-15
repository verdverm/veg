package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLimitsDecodeAndValidate(t *testing.T) {
	var p Policy
	input := `{"limits":{"session":{"maxTurns":-1},"turn":{"maxBatchSize":4},"step":{"maxToolCalls":3},"tools":{"maxOutputTokens":-1,"fs_read":{"maxBatchSize":2}}},"trim":{"session":{"unit":"lines","first":200}}}`
	if err := json.Unmarshal([]byte(input), &p); err != nil {
		t.Fatal(err)
	}
	if p.Limits.Session.MaxTurns == nil || *p.Limits.Session.MaxTurns != -1 {
		t.Fatalf("maxTurns = %v", p.Limits.Session.MaxTurns)
	}
	if got := p.Limits.Step.MaxToolCalls; got == nil || *got != 3 {
		t.Fatalf("step maxToolCalls = %v", got)
	}
	if got := p.Limits.Tools.Rules["fs_read"].MaxBatchSize; got == nil || *got != 2 {
		t.Fatalf("fs_read maxBatchSize = %v", got)
	}
	if got := p.Limits.Tools.Limits.MaxOutputTokens; got == nil || *got != -1 {
		t.Fatalf("tools maxOutputTokens = %v", got)
	}
	if p.Trim.Session == nil || p.Trim.Session.Unit != "lines" || p.Trim.Session.First != 200 {
		t.Fatalf("trim = %+v", p.Trim.Session)
	}
	if err := ValidatePolicy(p); err != nil {
		t.Fatal(err)
	}
	negative := -2
	p.Limits.Tools.Limits.MaxBatchSize = &negative
	if err := ValidateLimits(p.Limits); err == nil {
		t.Fatal("values below -1 must be rejected")
	}
}

func TestLimitsRejectUnknownSelector(t *testing.T) {
	var l Limits
	if err := json.Unmarshal([]byte(`{"tools":{"fs-read":{}}}`), &l); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLimits(l); err == nil {
		t.Fatal("unknown selector was accepted")
	}
}

func TestGuidanceDecode(t *testing.T) {
	var g Guidance
	input := `{"session":{"maxTurns":"stop"},"turn":{},"step":{},"tools":{"maxBatchSize":"smaller","exec":{"maxOutputTokens":"narrow command"}}}`
	if err := json.Unmarshal([]byte(input), &g); err != nil {
		t.Fatal(err)
	}
	if got := g.Tools.Rules["exec"].MaxOutputTokens; got != "narrow command" {
		t.Fatalf("exec guidance = %q", got)
	}
	if got := g.Tools.Guidance.MaxBatchSize; got != "smaller" {
		t.Fatalf("tool guidance = %q", got)
	}
	if got := g.Session.MaxTurns; got != "stop" {
		t.Fatalf("session guidance = %q", got)
	}
	if err := ValidateGuidance(g); err != nil {
		t.Fatal(err)
	}
}

func TestResolvePolicyMergesDefaultsAndReplacesProject(t *testing.T) {
	project := Policy{Limits: Limits{Turn: TurnLimits{MaxSteps: intp(200)}}}
	resolved := ResolvePolicy(project, nil)
	if resolved.Limits.Turn.MaxSteps == nil || *resolved.Limits.Turn.MaxSteps != 200 {
		t.Fatalf("project turn maxSteps = %v", resolved.Limits.Turn.MaxSteps)
	}
	// Built-in defaults are merged underneath.
	if resolved.Limits.Step.MaxToolCalls == nil || *resolved.Limits.Step.MaxToolCalls != 10 {
		t.Fatalf("default step maxToolCalls = %v", resolved.Limits.Step.MaxToolCalls)
	}

	// An agent policy replaces the project policy entirely; built-in defaults
	// still apply underneath.
	agent := Policy{Limits: Limits{Tools: ToolLimitConfig{Limits: UnitLimits{MaxBatchSize: intp(2)}}}}
	resolved = ResolvePolicy(project, &agent)
	if resolved.Limits.Turn.MaxSteps == nil || *resolved.Limits.Turn.MaxSteps != 100 {
		t.Fatalf("project turn limit leaked into agent policy: %v", resolved.Limits.Turn.MaxSteps)
	}
	if resolved.Limits.Tools.Limits.MaxBatchSize == nil || *resolved.Limits.Tools.Limits.MaxBatchSize != 2 {
		t.Fatalf("agent maxBatchSize = %v", resolved.Limits.Tools.Limits.MaxBatchSize)
	}
	if resolved.Limits.Tools.Limits.MaxOutputTokens == nil || *resolved.Limits.Tools.Limits.MaxOutputTokens != 10500 {
		t.Fatalf("default tools maxOutputTokens = %v", resolved.Limits.Tools.Limits.MaxOutputTokens)
	}
}

func TestMergeLimitsKeepsPerSelectorRules(t *testing.T) {
	base := Limits{Tools: ToolLimitConfig{
		Limits: UnitLimits{MaxOutputTokens: intp(5000)},
		Rules:  map[string]ToolLimitRule{"exec": {MaxOutputTokens: intp(10000)}},
	}}
	override := Limits{Tools: ToolLimitConfig{
		Rules: map[string]ToolLimitRule{"exec": {MaxBatchSize: intp(3)}, "fs_read": {MaxOutputTokens: intp(8000)}},
	}}
	merged := MergeLimits(base, override)
	if got := merged.Tools.Rules["exec"].MaxOutputTokens; got == nil || *got != 10000 {
		t.Fatalf("exec maxOutputTokens lost: %v", got)
	}
	if got := merged.Tools.Rules["exec"].MaxBatchSize; got == nil || *got != 3 {
		t.Fatalf("exec maxBatchSize = %v", got)
	}
	if got := merged.Tools.Rules["fs_read"].MaxOutputTokens; got == nil || *got != 8000 {
		t.Fatalf("fs_read maxOutputTokens = %v", got)
	}
	if got := merged.Tools.Limits.MaxOutputTokens; got == nil || *got != 5000 {
		t.Fatalf("base tool limit lost: %v", got)
	}
}

// Batch size is a tool-scope concept: it bounds one tool call's request list.
// The schema must not advertise it at session or turn scope, where no check
// could ever read it.
func TestBatchSizeIsToolScopeOnly(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "schemas", "agentic", "policy.cue"))
	if err != nil {
		t.Fatal(err)
	}
	schema := string(src)
	limitsStart := strings.Index(schema, "#Limits:")
	rulesStart := strings.Index(schema, "#ToolLimitRule:")
	if limitsStart < 0 || rulesStart < 0 || rulesStart < limitsStart {
		t.Fatalf("could not find the #Limits block in the schema")
	}
	limits := schema[limitsStart:rulesStart]
	for _, scope := range []string{"session", "turn", "step"} {
		block := cueScopeBlock(t, limits, scope)
		if strings.Contains(block, "maxBatchSize") {
			t.Fatalf("%s scope declares maxBatchSize:\n%s", scope, block)
		}
	}
	if block := cueScopeBlock(t, limits, "tools"); !strings.Contains(block, "maxBatchSize") {
		t.Fatalf("tools scope lost maxBatchSize:\n%s", block)
	}
}

// cueScopeBlock extracts the braced body of a top-level scope in a schema
// block, so a test can assert on one scope alone.
func cueScopeBlock(t *testing.T, block, scope string) string {
	t.Helper()
	marker := "\t" + scope + ": {"
	start := strings.Index(block, marker)
	if start < 0 {
		t.Fatalf("scope %q not found", scope)
	}
	depth := 0
	for i := start; i < len(block); i++ {
		switch block[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return block[start : i+1]
			}
		}
	}
	t.Fatalf("scope %q is not closed", scope)
	return ""
}

// A malformed scalar in a flat selector map is an error, not an unset
// limit. maxOutputTokens: "5000" silently disabling the cap is the failure.
func TestToolLimitSelectorRejectsMalformedScalar(t *testing.T) {
	var l Limits
	err := json.Unmarshal([]byte(`{"tools":{"maxOutputTokens":"5000"}}`), &l)
	if err == nil {
		t.Fatalf("malformed maxOutputTokens decoded to %v, want an error", l.Tools.Limits.MaxOutputTokens)
	}
	err = json.Unmarshal([]byte(`{"tools":{"maxBatchSize":1.5}}`), &l)
	if err == nil {
		t.Fatal("non-integer maxBatchSize accepted")
	}
	var g Guidance
	err = json.Unmarshal([]byte(`{"tools":{"maxToolCalls":7}}`), &g)
	if err == nil {
		t.Fatalf("numeric maxToolCalls guidance accepted as %q", g.Tools.Guidance.MaxToolCalls)
	}
}

func TestValidateTrimRejectsBadSpecs(t *testing.T) {
	if err := ValidateTrim(Trim{Session: &TrimSpec{Unit: "chars", First: 1}}); err == nil {
		t.Fatal("bad unit accepted")
	}
	if err := ValidateTrim(Trim{Tools: &TrimSpec{Unit: "lines", First: 0}}); err == nil {
		t.Fatal("non-positive first accepted")
	}
	if err := ValidateTrim(Trim{Step: &TrimSpec{Unit: "tokens", First: 10}}); err != nil {
		t.Fatalf("valid trim rejected: %v", err)
	}
}

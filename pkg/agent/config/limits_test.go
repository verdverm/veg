package config

import (
	"encoding/json"
	"testing"
)

func TestLimitsDecodeAndValidate(t *testing.T) {
	var l Limits
	input := `{"session":{"limits":{"maxTurns":-1},"turn":{"maxBatchSize":4},"event":{}},"tools":{"limits":{"maxOutputTokens":-1},"fs_read":{"limits":{"maxBatchSize":2}}}}`
	if err := json.Unmarshal([]byte(input), &l); err != nil {
		t.Fatal(err)
	}
	if l.Session.Limits.MaxTurns == nil || *l.Session.Limits.MaxTurns != -1 {
		t.Fatalf("maxTurns = %v", l.Session.Limits.MaxTurns)
	}
	if got := l.Tools.Rules["fs_read"].Limits.MaxBatchSize; got == nil || *got != 2 {
		t.Fatalf("fs_read maxBatchSize = %v", got)
	}
	if err := ValidateLimits(l); err != nil {
		t.Fatal(err)
	}
	negative := -2
	l.Tools.Limits.MaxBatchSize = &negative
	if err := ValidateLimits(l); err == nil {
		t.Fatal("values below -1 must be rejected")
	}
}

func TestLimitsRejectUnknownSelector(t *testing.T) {
	var l Limits
	if err := json.Unmarshal([]byte(`{"tools":{"fs-read":{"limits":{}}}}`), &l); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLimits(l); err == nil {
		t.Fatal("unknown selector was accepted")
	}
}

func TestGuidanceDecode(t *testing.T) {
	var g Guidance
	input := `{"session":{"limits":{"maxTurns":"stop"},"turn":{},"event":{}},"tools":{"guidance":{"maxBatchSize":"smaller"},"exec":{"guidance":{"maxOutputTokens":"narrow command"}}}}`
	if err := json.Unmarshal([]byte(input), &g); err != nil {
		t.Fatal(err)
	}
	if got := g.Tools.Rules["exec"].Guidance.MaxOutputTokens; got != "narrow command" {
		t.Fatalf("exec guidance = %q", got)
	}
	if err := ValidateGuidance(g); err != nil {
		t.Fatal(err)
	}
}

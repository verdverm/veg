package policy

import (
	"context"
	"strings"
	"testing"

	"github.com/verdverm/veg/pkg/agent/config"
)

func TestTrimUnits(t *testing.T) {
	p := compileLimits(t, config.Limits{})
	out := strings.Join([]string{"one", "two", "three", "four", "five"}, "\n")
	if got := p.TrimUnits(context.Background(), out, 2, "lines"); got != "one\ntwo\n" {
		t.Fatalf("lines trim = %q", got)
	}
	if got := p.TrimUnits(context.Background(), out, 3, "tokens"); got == out || got == "" {
		t.Fatalf("tokens trim = %q", got)
	}
	// Unknown units and negative keeps leave the text alone.
	if got := p.TrimUnits(context.Background(), out, 2, "chars"); got != out {
		t.Fatalf("unknown unit changed text: %q", got)
	}
	if got := p.TrimUnits(context.Background(), out, -1, "tokens"); got != out {
		t.Fatalf("negative keep changed text: %q", got)
	}
}

func TestFirstLines(t *testing.T) {
	if got := FirstLines("a\nb\nc", 2); got != "a\nb\n" {
		t.Fatalf("first lines = %q", got)
	}
	if got := FirstLines("a\nb", 10); got != "a\nb" {
		t.Fatalf("oversized keep = %q", got)
	}
	if got := FirstLines("a\nb", 0); got != "" {
		t.Fatalf("zero keep = %q", got)
	}
}

func TestTrimTextBypassesWithoutSpec(t *testing.T) {
	p := compileLimits(t, config.Limits{})
	if got := p.TrimText(context.Background(), "tools", "unchanged", nil); got != "unchanged" {
		t.Fatalf("no-spec trim = %q", got)
	}
}

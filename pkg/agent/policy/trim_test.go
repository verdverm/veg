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
	if got := p.TrimUnits(context.Background(), out, 3, "tokens"); got == out || got == "" {
		t.Fatalf("tokens trim = %q", got)
	}
	// Trim is token-only: any other unit and a negative keep leave text alone.
	if got := p.TrimUnits(context.Background(), out, 2, "lines"); got != out {
		t.Fatalf("non-token unit changed text: %q", got)
	}
	if got := p.TrimUnits(context.Background(), out, -1, "tokens"); got != out {
		t.Fatalf("negative keep changed text: %q", got)
	}
}

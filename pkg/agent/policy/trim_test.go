package policy

import (
	"context"
	"strings"
	"testing"

	"github.com/verdverm/veg/pkg/agent/config"
)

func TestTrimTokens(t *testing.T) {
	p := compileLimits(t, config.Limits{})
	out := strings.Join([]string{"one", "two", "three", "four", "five"}, "\n")
	if got := p.TrimTokens(context.Background(), out, 3); got == out || got == "" {
		t.Fatalf("tokens trim = %q", got)
	}
	// A negative keep and a nil truncator leave the text alone.
	if got := p.TrimTokens(context.Background(), out, -1); got != out {
		t.Fatalf("negative keep changed text: %q", got)
	}
	if got := (&Policy{}).TrimTokens(context.Background(), out, 2); got != out {
		t.Fatalf("nil truncator changed text: %q", got)
	}
}

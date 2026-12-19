package chrome

// The chrome is pure string assembly: measurement, separation, and alignment
// are exercised only indirectly by the route goldens, which strip styling and
// use one size per route. These pin the two behaviors those goldens cannot see
// — what the pieces are, and that the row is exactly as wide as it was told.

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
)

func TestHeaderCrumbsAndTitle(t *testing.T) {
	theme := core.DefaultTheme()
	header := goldentest.Normalize(Header(theme, 60, "veg", "agent/sessions", "sessions"))

	if lines := strings.Split(header, "\n"); len(lines) != 1 {
		t.Fatalf("header is %d lines, want 1:\n%s", len(lines), header)
	}
	for _, want := range []string{"veg", "agent", "sessions"} {
		if !strings.Contains(header, want) {
			t.Errorf("header missing %q:\n%s", want, header)
		}
	}
	if !strings.Contains(header, CrumbSeparator) {
		t.Errorf("header missing the crumb separator:\n%s", header)
	}
	if got := lipgloss.Width(header); got != 60 {
		t.Errorf("header width = %d, want 60:\n%s", got, header)
	}
}

// A title that cannot fit is dropped rather than wrapped: a wrapped header
// would add a row and break the measured chrome height.
func TestHeaderDegradesAtSmallWidths(t *testing.T) {
	theme := core.DefaultTheme()
	for _, width := range []int{0, 1, 5, 12} {
		header := goldentest.Normalize(Header(theme, width, "veg", "agent/sessions", "sessions"))
		if lines := strings.Split(header, "\n"); len(lines) != 1 {
			t.Errorf("width %d: header is %d lines, want 1:\n%s", width, len(lines), header)
		}
	}
}

func TestStatusBarPlacesHintsRightAndStatusesLeft(t *testing.T) {
	theme := core.DefaultTheme()
	statuses := []string{theme.Text().Render("mock runtime")}
	hints := []key.Binding{
		key.NewBinding(key.WithKeys("ctrl+space"), key.WithHelp("ctrl+space", "commands")),
		key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
	}

	bar := goldentest.Normalize(StatusBar(theme, 60, statuses, hints))
	if lines := strings.Split(bar, "\n"); len(lines) != 1 {
		t.Fatalf("status bar is %d lines, want 1:\n%s", len(lines), bar)
	}
	if !strings.HasPrefix(bar, "mock runtime") {
		t.Errorf("statuses are not on the left:\n%s", bar)
	}
	if !strings.HasSuffix(bar, "ctrl+space/ctrl+c") {
		t.Errorf("hints are not on the right:\n%s", bar)
	}
	if got := lipgloss.Width(bar); got != 60 {
		t.Errorf("status bar width = %d, want 60:\n%s", got, bar)
	}
}

// A disabled or help-less binding contributes nothing, and an empty side is
// dropped rather than leaving a gutter of spaces.
func TestStatusBarOmitsEmptySides(t *testing.T) {
	theme := core.DefaultTheme()
	disabled := key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "x"))
	disabled.SetEnabled(false)

	if got := goldentest.Normalize(StatusBar(theme, 40, nil, nil)); got != "" {
		t.Errorf("empty status bar = %q, want empty", got)
	}
	if got := goldentest.Normalize(StatusBar(theme, 40, nil, []key.Binding{disabled})); got != "" {
		t.Errorf("status bar with only a disabled hint = %q, want empty", got)
	}
	if got := goldentest.Normalize(StatusBar(theme, 40, []string{"left"}, []key.Binding{disabled})); got != "left" {
		t.Errorf("status bar with no hints = %q, want %q", got, "left")
	}
}

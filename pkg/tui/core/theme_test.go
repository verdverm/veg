package core

// A theme that only differs in one mode is a theme that only works in one mode.
// These pin the two directions the review found: the hardcoded text/dim colors
// and the push that never reached a page built after the flip.

import (
	"image/color"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Every semantic style has to render differently between light and dark, text
// and dim included: they are the two most-used styles (most content, help keys
// and hints) and both were single hardcoded values, so a light terminal got
// near-white on white.
func TestThemeColorsDifferPerMode(t *testing.T) {
	dark := NewTheme(true)
	light := NewTheme(false)

	styles := map[string]func(Theme) lipgloss.Style{
		"text":       Theme.Text,
		"accent":     Theme.Accent,
		"selected":   Theme.Selected,
		"header":     Theme.Header,
		"status bar": Theme.StatusBar,
		"heading":    Theme.Heading,
		"dim":        Theme.Dim,
		"statusOK":   Theme.StatusOK,
		"statusWarn": Theme.StatusWarn,
		"statusErr":  Theme.StatusErr,
	}
	for name, style := range styles {
		if got, want := style(light).Render("x"), style(dark).Render("x"); got == want {
			t.Errorf("%s renders identically in both modes (%q); a color is not going through LightDark", name, got)
		}
	}
}

// A border color has no inline text to compare, so compare the border styles'
// own rendering of the same blank block.
func TestThemeBorderDiffersPerMode(t *testing.T) {
	dark := NewTheme(true).Border().Render(" ")
	light := NewTheme(false).Border().Render(" ")
	if dark == light {
		t.Errorf("border renders identically in both modes (%q)", dark)
	}
}

// The router's construction context is what a page built after a flip receives.
// A page first visited after a BackgroundColorMsg used to be built with the
// theme the router captured in New, back when it was dark — including the
// not-found page a bad path lands on.
func TestRouterSetThemeReachesPagesBuiltLater(t *testing.T) {
	table := NewRouteTable()
	var got []Theme
	for _, pattern := range []string{"home", "late"} {
		if err := table.Add(pattern, func(ctx PageCtx, _ map[string]string) Page {
			got = append(got, ctx.Theme)
			return &testPage{route: pattern}
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := table.Add(NotFound, NotFoundPage()); err != nil {
		t.Fatal(err)
	}

	r := NewRouter(table, PageCtx{Theme: DefaultTheme()})
	if _, err := r.Navigate("home", nil); err != nil {
		t.Fatal(err)
	}

	light := NewTheme(false)
	r.SetTheme(light)

	if _, err := r.Navigate("late", nil); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].IsDark() {
		t.Errorf("page built after the flip got a dark theme, want the light one")
	}

	nf, err := r.NavigateOrNotFound("no/such/route", nil)
	if err != nil {
		t.Fatal(err)
	}
	nfp, ok := nf.(*notFoundPage)
	if !ok {
		t.Fatalf("not-found page has type %T", nf)
	}
	if nfp.t.IsDark() {
		t.Error("not-found page built after the flip still has the startup theme")
	}
}

// A message from the terminal is the only category the modal rule routes to an
// open dialog; the missing PasteStart and key release were the two that fell
// through to a background page.
func TestIsUserInputCoversPasteAndKeyRelease(t *testing.T) {
	inputs := []tea.Msg{
		tea.KeyPressMsg{Code: 'a'},
		tea.KeyReleaseMsg{Code: 'a'},
		tea.PasteMsg{Content: "x"},
		tea.PasteStartMsg{},
		tea.PasteEndMsg{},
		tea.MouseMsg(tea.MouseClickMsg{}),
		LayerHitMsg{},
	}
	for _, msg := range inputs {
		if !IsUserInput(msg) {
			t.Errorf("IsUserInput(%T) = false, want true", msg)
		}
	}
	if IsUserInput("ordinary message") {
		t.Error("a non-input message was classified as user input")
	}
	if IsUserInput(tea.WindowSizeMsg{Width: 1, Height: 1}) {
		t.Error("a window resize was classified as user input")
	}
	if IsUserInput(tea.BackgroundColorMsg{Color: color.White}) {
		t.Error("a background color report was classified as user input")
	}
}

package core

import "charm.land/lipgloss/v2"

// Theme is an immutable set of styles derived from the terminal background.
// It is rebuilt per light/dark flip and threaded through constructors; there
// is no package-level mutable style state, which keeps parallel tests safe.
type Theme struct {
	isDark bool

	text     lipgloss.Style
	accent   lipgloss.Style
	border   lipgloss.Style
	selected lipgloss.Style

	statusOK   lipgloss.Style
	statusWarn lipgloss.Style
	statusErr  lipgloss.Style

	header  lipgloss.Style
	status  lipgloss.Style
	dialog  lipgloss.Style
	heading lipgloss.Style
	dim     lipgloss.Style
}

// NewTheme builds a Theme for the given background. Colors are semantic: call
// sites ask for Text()/Accent()/StatusOK() and never pick color numbers.
func NewTheme(isDark bool) Theme {
	ld := lipgloss.LightDark(isDark)

	// Every color goes through LightDark, text and dim included: Text() is most
	// content, and Dim() is help keys, hints, and the status bar, so hardcoding
	// them rendered near-white on white in a light terminal.
	text := ld(lipgloss.Color("#F2F0FF"), lipgloss.Color("#1E1D28"))
	dim := ld(lipgloss.Color("#8A88A0"), lipgloss.Color("#6B6980"))
	accent := ld(lipgloss.Color("#A77EF8"), lipgloss.Color("#7D56F4"))
	border := ld(lipgloss.Color("#3C3A50"), lipgloss.Color("#B9B6D4"))
	selected := ld(lipgloss.Color("#874BFD"), lipgloss.Color("#5B2FD6"))
	ok := ld(lipgloss.Color("#5FD08A"), lipgloss.Color("#1E874B"))
	warn := ld(lipgloss.Color("#E8C468"), lipgloss.Color("#9A7317"))
	err := ld(lipgloss.Color("#F2555A"), lipgloss.Color("#B02A2F"))

	return Theme{
		isDark: isDark,

		text:     lipgloss.NewStyle().Foreground(text),
		accent:   lipgloss.NewStyle().Foreground(accent),
		border:   lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(border),
		selected: lipgloss.NewStyle().Foreground(selected).Bold(true),

		statusOK:   lipgloss.NewStyle().Foreground(ok),
		statusWarn: lipgloss.NewStyle().Foreground(warn),
		statusErr:  lipgloss.NewStyle().Foreground(err),

		header:  lipgloss.NewStyle().Foreground(accent).Bold(true),
		status:  lipgloss.NewStyle().Foreground(dim),
		dialog:  lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(accent),
		heading: lipgloss.NewStyle().Foreground(accent).Bold(true),
		dim:     lipgloss.NewStyle().Foreground(dim),
	}
}

// DefaultTheme is the dark theme, used before the terminal reports its
// background (and by tests, which pin the color profile anyway).
func DefaultTheme() Theme { return NewTheme(true) }

func (t Theme) IsDark() bool               { return t.isDark }
func (t Theme) Text() lipgloss.Style       { return t.text }
func (t Theme) Accent() lipgloss.Style     { return t.accent }
func (t Theme) Border() lipgloss.Style     { return t.border }
func (t Theme) Selected() lipgloss.Style   { return t.selected }
func (t Theme) StatusOK() lipgloss.Style   { return t.statusOK }
func (t Theme) StatusWarn() lipgloss.Style { return t.statusWarn }
func (t Theme) StatusErr() lipgloss.Style  { return t.statusErr }
func (t Theme) Header() lipgloss.Style     { return t.header }
func (t Theme) StatusBar() lipgloss.Style  { return t.status }
func (t Theme) Dialog() lipgloss.Style     { return t.dialog }
func (t Theme) Heading() lipgloss.Style    { return t.heading }
func (t Theme) Dim() lipgloss.Style        { return t.dim }

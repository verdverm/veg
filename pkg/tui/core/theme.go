package core

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Theme is an immutable styling value derived from the terminal background.
// It is constructed once (per isDark) and threaded through constructors;
// there is no package-level mutable style state.
type Theme struct {
	Dark bool

	text      lipgloss.Style
	muted     lipgloss.Style
	accent    lipgloss.Style
	border    lipgloss.Style
	selected  lipgloss.Style
	statusOK  lipgloss.Style
	statusErr lipgloss.Style

	header lipgloss.Style
	status lipgloss.Style
}

// NewTheme builds a Theme for the given background. Colors are semantic:
// text, muted, accent, border, selected, statusOK, statusErr.
func NewTheme(dark bool) Theme {
	ld := lipgloss.LightDark(dark)

	text := lipgloss.NewStyle().Foreground(ld(col("#f1f1f1"), col("#333333")))
	accent := lipgloss.NewStyle().Foreground(ld(col("#7dd3fc"), col("#2563eb")))

	return Theme{
		Dark: dark,

		text:      text,
		muted:     text.Foreground(ld(col("#8b8b8b"), col("#767676"))),
		accent:    accent,
		border:    lipgloss.NewStyle().BorderForeground(ld(col("#494949"), col("#c4c4c4"))),
		selected:  accent.Background(ld(col("#164e63"), col("#dbeafe"))),
		statusOK:  lipgloss.NewStyle().Foreground(ld(col("#4ade80"), col("#15803d"))),
		statusErr: lipgloss.NewStyle().Foreground(ld(col("#f87171"), col("#b91c1c"))),

		header: lipgloss.NewStyle().
			Foreground(ld(col("#f1f1f1"), col("#333333"))).
			Background(ld(col("#1e1e2e"), col("#e8e8e8"))).
			Padding(0, 1),
		status: lipgloss.NewStyle().
			Foreground(ld(col("#8b8b8b"), col("#767676"))).
			Background(ld(col("#181825"), col("#f2f2f2"))).
			Padding(0, 1),
	}
}

func (t Theme) Text() lipgloss.Style      { return t.text }
func (t Theme) Muted() lipgloss.Style     { return t.muted }
func (t Theme) Accent() lipgloss.Style    { return t.accent }
func (t Theme) Border() lipgloss.Style    { return t.border }
func (t Theme) Selected() lipgloss.Style  { return t.selected }
func (t Theme) StatusOK() lipgloss.Style  { return t.statusOK }
func (t Theme) StatusErr() lipgloss.Style { return t.statusErr }
func (t Theme) Header() lipgloss.Style    { return t.header }
func (t Theme) Status() lipgloss.Style    { return t.status }

func col(s string) color.Color {
	return lipgloss.Color(s)
}

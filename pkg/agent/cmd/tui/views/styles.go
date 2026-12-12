package views

import (
	"strconv"

	"charm.land/lipgloss/v2"
	"github.com/verdverm/veg/pkg/config"
)

var (
	docStyle = lipgloss.NewStyle()

	activeTabStyle, inactiveTabStyle, windowStyle = themeStyles(true)
)

func themeStyles(isDark bool) (active, inactive, window lipgloss.Style) {
	lightDark := lipgloss.LightDark(isDark)
	highlightText := lightDark(lipgloss.Color("#a77ef8"), lipgloss.Color("#a083fa"))
	highlightColor := lightDark(lipgloss.Color("#874BFD"), lipgloss.Color("#7D56F4"))

	inactive = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).Padding(0, 1)
	active = inactive.Foreground(highlightText).BorderForeground(highlightColor)
	window = lipgloss.NewStyle().
		BorderForeground(highlightColor).
		Padding(1, 1).
		Align(lipgloss.Left).
		Border(lipgloss.NormalBorder())
	return active, inactive, window
}

func applyTheme(isDark bool) {
	activeTabStyle, inactiveTabStyle, windowStyle = themeStyles(isDark)
}

var activityStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))

var inputStyle = lipgloss.NewStyle().Border(lipgloss.NormalBorder(), true, false, true)
var activityErrStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))

// -----------------------------------------------------------------------------
// Info-area colors (ansi-256)
//
// One color number per piece of the session info area and of the per-message /
// per-turn summary lines. Values come from the CUE theme, tui.theme.agent.chat
// (pkg/config.ChatTheme), and every style below is derived from that tree
// rather than hardcoded.

func colorStyle(n int) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(strconv.Itoa(n)))
}

// chatTheme is the tree the styles and the gauge were built from.
var chatTheme config.ChatTheme

var (
	infoSrcStyle        lipgloss.Style
	infoGitTagStyle     lipgloss.Style
	infoFilesDelStyle   lipgloss.Style
	infoFilesAddStyle   lipgloss.Style
	infoFilesModStyle   lipgloss.Style
	infoTitleStyle      lipgloss.Style
	infoStatusNewStyle  lipgloss.Style
	infoStatusRunStyle  lipgloss.Style
	infoStatusDoneStyle lipgloss.Style

	infoAgentStyle lipgloss.Style
	infoModelStyle lipgloss.Style
	infoEnvStyle   lipgloss.Style

	infoDurationStyle  lipgloss.Style
	infoTokensStyle    lipgloss.Style
	infoCacheRateStyle lipgloss.Style

	infoMsgMarkerStyle lipgloss.Style
	infoMsgCacheStyle  lipgloss.Style
	infoMsgDownStyle   lipgloss.Style
	infoMsgDurStyle    lipgloss.Style
	infoTurnStatsStyle lipgloss.Style

	infoCostStyle lipgloss.Style
)

// setChatTheme points every info-area style at one theme. It runs from
// InitialModel, after the core runtime has loaded the CUE config, so
// `tui.theme` values apply on restart rather than at compile time.
func setChatTheme(t config.ChatTheme) {
	chatTheme = t

	src := colorStyle(t.Src)
	infoSrcStyle = src
	git := colorStyle(t.Git.Branch)
	infoGitTagStyle = git
	filesDel := colorStyle(t.Git.Files.Del)
	infoFilesDelStyle = filesDel
	filesAdd := colorStyle(t.Git.Files.Add)
	infoFilesAddStyle = filesAdd
	infoFilesModStyle = colorStyle(t.Git.Files.Mod)
	infoTitleStyle = colorStyle(t.Title)
	infoStatusNewStyle = colorStyle(t.Status.New)
	infoStatusRunStyle = colorStyle(t.Status.Running)
	infoStatusDoneStyle = colorStyle(t.Status.Done)

	infoAgentStyle = colorStyle(t.Agent)
	infoModelStyle = colorStyle(t.Model)
	infoEnvStyle = colorStyle(t.Env)

	infoDurationStyle = colorStyle(t.Duration)
	infoTokensStyle = colorStyle(t.Tokens)
	infoCacheRateStyle = colorStyle(t.CacheRate)

	infoMsgMarkerStyle = colorStyle(t.Msg.Marker)
	infoMsgCacheStyle = colorStyle(t.Msg.Cache)
	infoMsgDownStyle = colorStyle(t.Msg.Down)
	infoMsgDurStyle = colorStyle(t.Msg.Duration)
	infoTurnStatsStyle = colorStyle(t.Turn.Stats)

	infoCostStyle = colorStyle(t.Cost)
}

// applyConfigTheme builds the info-area styles from the decoded config.
func applyConfigTheme() {
	setChatTheme(config.Veg.Tui.Theme.Agent.Chat)
}

// gaugeStyle is the color for a context-window usage percentage. Each level is
// the color once its threshold is reached, blending toward the next as usage
// climbs, so the gauge shifts gradually instead of stepping.
func gaugeStyle(pct float64) lipgloss.Style {
	levels := chatTheme.Gauge.Levels
	if len(levels) == 0 {
		return infoTokensStyle
	}
	level := 0
	for i, l := range levels {
		if pct >= l.Pct {
			level = i
		}
	}
	cur := levels[level].Color
	next := level + 1
	if next < len(levels) {
		span := levels[next].Pct - levels[level].Pct
		if span > 0 {
			t := min(1.0, max(0.0, (pct-levels[level].Pct)/span))
			return colorStyle(blend256(cur, levels[next].Color, t))
		}
	}
	return colorStyle(cur)
}

// cube256 decodes a color from the 6x6x6 cube. Anything outside it (the 16
// named colors and the grayscale ramp) is unblendable and is left alone.
func cube256(n int) (r, g, b int, ok bool) {
	if n < 16 || n > 231 {
		return 0, 0, 0, false
	}
	n -= 16
	r, n = n/36, n%36
	g, b = n/6, n%6
	return r, g, b, true
}

// blend256 mixes two cube colors with t in [0,1] and returns a 256 index.
func blend256(from, to int, t float64) int {
	if t <= 0 {
		return from
	}
	fr, fg, fb, ok1 := cube256(from)
	tr, tg, tb, ok2 := cube256(to)
	if !ok1 || !ok2 {
		return from
	}
	t = min(1.0, t)
	mix := func(a, b int) int { return int(float64(a) + float64(b-a)*t + 0.5) }
	return 16 + mix(fr, tr)*36 + mix(fg, tg)*6 + mix(fb, tb)
}

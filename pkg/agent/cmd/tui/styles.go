package tui

import (
	"strconv"

	"charm.land/lipgloss/v2"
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
// per-turn summary lines. Change a number here to recolor that piece; the same
// style is shared by every place that piece appears.

// first line, left to right
const (
	colorSrc      = 57
	colorGitTag   = 39
	colorFilesDel = 1
	colorFilesAdd = 2
	colorFilesMod = 3
	colorTitle    = 13

	colorStatusNew  = 35
	colorStatusRun  = 227
	colorStatusDone = 35
)

// second line, left to right
const (
	colorAgent = 171
	colorModel = 153
	colorEnv   = 149
)

// the rest of both lines, and the summary lines in history
const (
	colorDuration     = 15
	colorTokens       = 15
	colorCacheRate    = 15
	colorStatusMarker = 15
	colorMsgMarker    = 15
	colorMsgCache     = 15
	colorMsgDown      = 15
	colorMsgDur       = 15
	colorTurnStats    = 15
)

// the amount, on the session info area and on the summary lines alike
const colorCost = 155

func colorStyle(n int) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(strconv.Itoa(n)))
}

var (
	infoSrcStyle        = colorStyle(colorSrc)
	infoGitTagStyle     = colorStyle(colorGitTag)
	infoFilesDelStyle   = colorStyle(colorFilesDel)
	infoFilesAddStyle   = colorStyle(colorFilesAdd)
	infoFilesModStyle   = colorStyle(colorFilesMod)
	infoTitleStyle      = colorStyle(colorTitle)
	infoStatusNewStyle  = colorStyle(colorStatusNew)
	infoStatusRunStyle  = colorStyle(colorStatusRun)
	infoStatusDoneStyle = colorStyle(colorStatusDone)

	infoAgentStyle = colorStyle(colorAgent)
	infoModelStyle = colorStyle(colorModel)
	infoEnvStyle   = colorStyle(colorEnv)

	infoDurationStyle  = colorStyle(colorDuration)
	infoTokensStyle    = colorStyle(colorTokens)
	infoCacheRateStyle = colorStyle(colorCacheRate)
	infoMarkerStyle    = colorStyle(colorStatusMarker)

	infoMsgMarkerStyle = colorStyle(colorMsgMarker)
	infoMsgCacheStyle  = colorStyle(colorMsgCache)
	infoMsgDownStyle   = colorStyle(colorMsgDown)
	infoMsgDurStyle    = colorStyle(colorMsgDur)
	infoTurnStatsStyle = colorStyle(colorTurnStats)

	infoCostStyle = colorStyle(colorCost)
)

// gaugeLevels maps context-window usage (%) to a color. Each entry is the color
// once its threshold is reached, blending toward the next level as usage climbs.
var gaugeLevels = []struct {
	pct   float64
	color int
}{
	{0, 38},
	{25, 227},
	{50, 214},
	{75, 202},
}

// gaugeStyle is the color for a context-window usage percentage.
func gaugeStyle(pct float64) lipgloss.Style {
	level := 0
	for i, l := range gaugeLevels {
		if pct >= l.pct {
			level = i
		}
	}
	cur := gaugeLevels[level].color
	next := level + 1
	if next < len(gaugeLevels) {
		span := gaugeLevels[next].pct - gaugeLevels[level].pct
		if span > 0 {
			t := min(1.0, max(0.0, (pct-gaugeLevels[level].pct)/span))
			return colorStyle(blend256(cur, gaugeLevels[next].color, t))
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

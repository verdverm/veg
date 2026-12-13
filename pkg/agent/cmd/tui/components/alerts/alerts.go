package alerts

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/lucasb-eyer/go-colorful"
	"github.com/mattn/go-runewidth"
	reflowansi "github.com/muesli/reflow/ansi"
)

// Alert positions. The alert overlays the rendered content at one of these
// corners.
type Position string

const (
	TopLeftPosition      Position = "TL"
	TopCenterPosition    Position = "TC"
	TopRightPosition     Position = "TR"
	BottomLeftPosition   Position = "BL"
	BottomCenterPosition Position = "BC"
	BottomRightPosition  Position = "BR"
)

// Alert levels with their display prefix and color.
type Level int

const (
	LevelInfo Level = iota
	LevelWarn
	LevelError
	LevelDebug
)

var (
	levelPrefix = map[Level]string{
		LevelInfo:  "(i)",
		LevelWarn:  "(!)",
		LevelError: "[!!]",
		LevelDebug: "(?)",
	}
	levelColor = map[Level]colorful.Color{
		LevelInfo:  parseColor("#00FF00"),
		LevelWarn:  parseColor("#FFFF00"),
		LevelError: parseColor("#FF0000"),
		LevelDebug: parseColor("#FF00FF"),
	}
	alertBackColor = parseColor("#000000")
)

func parseColor(hex string) colorful.Color {
	c, err := colorful.Hex(hex)
	if err != nil {
		panic(fmt.Sprintf("invalid alert color %q: %v", hex, err))
	}
	return c
}

// fadeDuration is how long the alert box blends in from the background color.
const fadeDuration = 300 * time.Millisecond

// alertState is the single live alert, if any.
type alertState struct {
	level    Level
	msg      string
	position Position
	start    time.Time
	end      time.Time
}

// Alerts floats notification messages over a view. It is not a bubbletea
// model: it holds no commands and needs no message routing. Show() arms an
// alert with a wall-clock expiry; Render() overlays it (fading in) while
// alive and clears it once expired, so nothing can strand it.
type Alerts struct {
	state    *alertState
	width    int
	minWidth int
}

func NewAlerts(width int) *Alerts {
	return &Alerts{width: width}
}

// WithMinWidth enables dynamic sizing between minWidth and the max width.
func (a *Alerts) WithMinWidth(min int) *Alerts {
	if min > a.width {
		min = a.width
	}
	a.minWidth = min
	return a
}

// Show arms an alert for dur. A later Show replaces the active one.
func (a *Alerts) Show(level Level, msg string, dur time.Duration, pos Position) {
	if msg == "" {
		return
	}
	if pos == "" {
		pos = BottomRightPosition
	}
	now := time.Now()
	a.state = &alertState{
		level:    level,
		msg:      msg,
		position: pos,
		start:    now,
		end:      now.Add(dur),
	}
}

// Active reports whether an alert is currently displayed.
func (a *Alerts) Active() bool {
	return a.state != nil && time.Now().Before(a.state.end)
}

// Dismiss clears the alert immediately.
func (a *Alerts) Dismiss() {
	a.state = nil
}

// Expire forces the expiry time into the past so tests can exercise the
// clear-on-expiry path without sleeping.
func (a *Alerts) Expire() {
	if a.state != nil {
		a.state.end = time.Now().Add(-time.Second)
	}
}

// Render overlays the active alert onto content and returns the result.
// Expired alerts are cleared during this call, so Render doubles as the
// lifecycle tick.
func (a *Alerts) Render(content string) string {
	if a.state == nil {
		return content
	}
	now := time.Now()
	if now.After(a.state.end) {
		a.state = nil
		return content
	}

	lerp := float64(now.Sub(a.state.start)) / float64(fadeDuration)
	if lerp > 1 {
		lerp = 1
	}

	notifString := a.renderAlert(a.state.level, a.state.msg, lerp)
	notifSplit, notifWidth := getLines(notifString)
	contentSplit, contentWidth := getLines(content)
	notifHeight := len(notifSplit)
	contentHeight := len(contentSplit)

	var builder strings.Builder
	for i := range contentHeight {
		if i > 0 {
			builder.WriteByte('\n')
		}
		builder.WriteString(overlayLine(a.state.position, contentSplit[i], notifSplit, i, notifHeight, contentHeight, notifWidth, contentWidth))
	}
	return builder.String()
}

// renderAlert builds the framed notification box, blended from black toward
// the level color by lerp.
func (a *Alerts) renderAlert(level Level, msg string, lerp float64) string {
	prefix := levelPrefix[level]
	fore := levelColor[level]

	newColor := alertBackColor.BlendLab(fore, lerp)
	lipColor := lipgloss.Color(newColor.Hex())

	newStyle := lipgloss.NewStyle().
		BorderStyle(lipgloss.RoundedBorder()).
		Foreground(lipColor).
		BorderForeground(lipColor).
		Padding(0, 1)

	frame := newStyle.GetHorizontalFrameSize()

	actualWidth := a.width
	if a.minWidth > 0 {
		messageText := fmt.Sprintf("%v %v", prefix, msg)
		messageWidth := lipgloss.Width(messageText) + frame
		switch {
		case messageWidth < a.minWidth:
			actualWidth = a.minWidth
		case messageWidth > a.width:
			actualWidth = a.width
		default:
			actualWidth = messageWidth
		}
	}
	newStyle = newStyle.Width(actualWidth)

	textWidth := actualWidth - frame
	if textWidth < 1 {
		textWidth = 1
	}
	content := hangingWrap(prefix, msg, textWidth)
	return newStyle.Render(content)
}

// ---------------------------------------------------------------------------
// Overlay positioning

func overlayLine(pos Position, contentLine string, notifLines []string, lineIdx, notifHeight, contentHeight, notifWidth, contentWidth int) string {
	var notifIdx int
	var showNotif bool

	switch pos {
	case TopLeftPosition, TopCenterPosition, TopRightPosition:
		showNotif = lineIdx < notifHeight
		notifIdx = lineIdx
	case BottomLeftPosition, BottomCenterPosition, BottomRightPosition:
		startLine := contentHeight - notifHeight
		if startLine < 0 {
			startLine = 0
		}
		if lineIdx >= startLine {
			showNotif = true
			notifIdx = lineIdx - startLine
		}
	}

	if !showNotif {
		return contentLine
	}

	notifLine := notifLines[notifIdx]

	switch pos {
	case TopLeftPosition, BottomLeftPosition:
		return notifLine + cutLeft(contentLine, notifWidth)

	case TopRightPosition, BottomRightPosition:
		keepWidth := contentWidth - notifWidth
		if keepWidth < 0 {
			return notifLine
		}
		contentLineWidth := reflowansi.PrintableRuneWidth(contentLine)
		if contentLineWidth < keepWidth {
			padding := strings.Repeat(" ", keepWidth-contentLineWidth)
			return contentLine + padding + notifLine
		}
		return cutRight(contentLine, keepWidth) + notifLine

	case TopCenterPosition, BottomCenterPosition:
		return overlayCenter(contentLine, notifLine, notifWidth, contentWidth)

	default:
		return notifLine + cutLeft(contentLine, notifWidth)
	}
}

func overlayCenter(contentLine, notifLine string, notifWidth, contentWidth int) string {
	leftPad := (contentWidth - notifWidth) / 2
	if leftPad < 0 {
		leftPad = 0
	}

	contentLen := reflowansi.PrintableRuneWidth(contentLine)
	if contentLen < leftPad {
		return notifLine + cutLeft(contentLine, notifWidth)
	}

	left := cutRight(contentLine, leftPad)
	rightStart := leftPad + notifWidth
	var right string
	if rightStart < contentLen {
		right = cutLeft(contentLine, rightStart)
	}
	return left + notifLine + right
}

// ---------------------------------------------------------------------------
// Text helpers

func getLines(s string) (lines []string, widest int) {
	lines = strings.Split(s, "\n")
	for _, l := range lines {
		w := reflowansi.PrintableRuneWidth(l)
		if widest < w {
			widest = w
		}
	}
	return lines, widest
}

func cutLeft(s string, cutWidth int) string {
	var (
		pos    int
		isAnsi bool
		ab     bytes.Buffer
		b      bytes.Buffer
	)
	for _, c := range s {
		var w int
		if c == reflowansi.Marker || isAnsi {
			isAnsi = true
			ab.WriteRune(c)
			if reflowansi.IsTerminator(c) {
				isAnsi = false
				if bytes.HasSuffix(ab.Bytes(), []byte("[0m")) {
					ab.Reset()
				}
			}
		} else {
			w = runewidth.RuneWidth(c)
		}

		if pos >= cutWidth {
			if b.Len() == 0 {
				if ab.Len() > 0 {
					b.Write(ab.Bytes())
				}
				if pos-cutWidth > 1 {
					b.WriteByte(' ')
					continue
				}
			}
			b.WriteRune(c)
		}
		pos += w
	}
	return b.String()
}

func cutRight(s string, keepWidth int) string {
	var (
		pos    int
		isAnsi bool
		ab     bytes.Buffer
		b      bytes.Buffer
	)

	for _, c := range s {
		var w int
		if c == reflowansi.Marker || isAnsi {
			isAnsi = true
			ab.WriteRune(c)
			if reflowansi.IsTerminator(c) {
				isAnsi = false
				b.Write(ab.Bytes())
				ab.Reset()
			}
			continue
		}

		w = runewidth.RuneWidth(c)
		if pos+w > keepWidth {
			break
		}

		b.WriteRune(c)
		pos += w
	}

	if b.Len() > 0 && !bytes.HasSuffix(b.Bytes(), []byte("[0m")) {
		b.WriteByte(reflowansi.Marker)
		b.WriteString("[0m")
	}

	return b.String()
}

func hangingWrap(prefix, msg string, textWidth int) string {
	prefix = prefix + " "
	indentW := lipgloss.Width(prefix)
	avail := textWidth - indentW
	if avail < 1 {
		return prefix + msg
	}
	message := lipgloss.NewStyle().Width(avail).Render(msg)
	return lipgloss.JoinHorizontal(lipgloss.Top, prefix, message)
}

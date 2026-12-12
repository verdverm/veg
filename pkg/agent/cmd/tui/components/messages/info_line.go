package messages

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/agent/cmd/tui/utils"
)

// InfoStyles are the styles of the one-line info area above a message.
// Each is applied to its own slice of the line.
type InfoStyles struct {
	Marker    lipgloss.Style
	Cache     lipgloss.Style
	Down      lipgloss.Style
	Dur       lipgloss.Style
	Cost      lipgloss.Style
	Env       lipgloss.Style
	TurnStats lipgloss.Style
}

// InfoLine renders the one-line info area above a message: marker, env,
// usage, elapsed time, turn counters, and cost. It is a plain formatter fed
// an Event; the Message owns it and composes its output.
type InfoLine struct {
	styles InfoStyles
}

func NewInfoLine(styles InfoStyles) InfoLine {
	return InfoLine{styles: styles}
}

// Render formats the info line for the event, or "" when there is nothing
// to show.
func (l InfoLine) Render(d Deps, evt *Event, complete bool) string {
	if evt == nil {
		return ""
	}
	marker := IconCheck
	if !complete {
		marker = iconPending
		if d.Processing() {
			marker = d.Spinner()
		}
	}
	line := []string{l.styles.Marker.Render(marker)}

	if evt.Env != "" {
		line = append(line, l.styles.Env.Render(IconEnv+" "+utils.TrimEnvRegistry(evt.Env)))
	}
	line = append(line, "·")

	if usage := evt.Usage; usage != nil {
		cacheRead := usage.CachedContentTokenCount
		rate := 0.0
		if usage.PromptTokenCount > 0 {
			rate = float64(cacheRead) / float64(usage.PromptTokenCount) * 100
		}
		line = append(line,
			l.styles.Cache.Render(fmt.Sprintf("cache %s/%s", utils.FmtTokens64(int64(cacheRead)), utils.FmtTokens64(int64(usage.PromptTokenCount)))),
			fmt.Sprintf("(%.1f%%)", rate),
			l.styles.Down.Render(fmt.Sprintf("%s %s", IconDown, utils.FmtTokens64(int64(usage.CandidatesTokenCount)))),
		)
	}
	line = append(line, "·")

	if !complete && d.Processing() {
		// Live work time: the event's own elapsed plus the time since its
		// last update. ClockMsg keeps this moving without new events.
		line = append(line, l.styles.Dur.Render(utils.FmtDuration(evt.Elapsed+d.Since(evt.Timestamp))))
	} else if evt.Elapsed > 0 {
		line = append(line, l.styles.Dur.Render(utils.FmtDuration(evt.Elapsed)))
	}

	line = append(line, l.styles.TurnStats.Render(evt.Position.TurnsEvents))
	line = append(line, "|")
	line = append(line, l.styles.Cost.Render("$"+evt.Cost))

	return strings.Join(line, " ")
}

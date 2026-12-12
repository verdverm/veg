package views

import (
	"time"

	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/messages"
)

// Transcript rendering lives in components/messages as a component tree
// (Session > Message > Part). The Model builds the Deps and InfoStyles each
// render needs; no rendering decisions live in this package.
type (
	toolVerbosity    = messages.ToolVerbosity
	thoughtVerbosity = messages.ThoughtVerbosity
)

const (
	toolVerbosityCompact = messages.ToolVerbosityCompact
	toolVerbosityPreview = messages.ToolVerbosityPreview
	toolVerbosityFull    = messages.ToolVerbosityFull

	thoughtVerbosityLine    = messages.ThoughtVerbosityLine
	thoughtVerbosityPreview = messages.ThoughtVerbosityPreview
	thoughtVerbosityFull    = messages.ThoughtVerbosityFull
)

// message glyphs shared with components/messages
const (
	iconCheck = messages.IconCheck
	iconEnv   = messages.IconEnv
	iconDown  = messages.IconDown
	iconCross = messages.IconCross
	iconBang  = messages.IconBang
)

// msgDeps snapshots the model state the transcript components read.
func (m *Model) msgDeps() messages.Deps {
	return messages.Deps{
		Spinner:          m.processingMarker,
		Processing:       m.sessionProcessing,
		Since:            time.Since,
		Styles:           messages.DefaultStyles(m.isDark),
		InfoStyles:       m.msgInfoStyles(),
		ToolVerbosity:    m.toolVerbosity,
		ThoughtVerbosity: m.thoughtVerbosity,
	}
}

// sessionProcessing reports whether a turn is mid-flight: a prompt is active
// or stream events are arriving.
func (m *Model) sessionProcessing() bool {
	return m.activePromptID != "" || len(m.streamingEvents) > 0
}

// processingMarker is the live spinner glyph shown for in-flight work.
func (m *Model) processingMarker() string {
	return m.spinner.View()
}

// msgInfoStyles wraps the themed per-message info styles for the transcript.
func (m *Model) msgInfoStyles() messages.InfoStyles {
	return messages.InfoStyles{
		Marker:    infoMsgMarkerStyle,
		Cache:     infoMsgCacheStyle,
		Down:      infoMsgDownStyle,
		Dur:       infoMsgDurStyle,
		Cost:      infoCostStyle,
		Env:       infoEnvStyle,
		TurnStats: infoTurnStatsStyle,
	}
}

package views

import (
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/messages"
)

// Transcript rendering lives in components/messages; the Model builds the
// Deps each render needs and exposes the entry color the renderer takes.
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

var (
	funcStyle = messages.ToolFuncStyle()
)

// msgDeps snapshots the model state the message renderers read.
func (m *Model) msgDeps() messages.Deps {
	return messages.Deps{
		CurrEnv:          m.currEnv,
		Spinner:          m.processingMarker,
		Processing:       m.sessionProcessing,
		Cost:             func(eventID string) string { cost, _ := m.eventCost(eventID); return cost },
		ToolProgress:     m.chat.toolProgress,
		ToolVerbosity:    m.toolVerbosity,
		ThoughtVerbosity: m.thoughtVerbosity,
	}
}

// message glyphs shared with components/messages
const (
	iconCheck = messages.IconCheck
	iconEnv   = messages.IconEnv
	iconDown  = messages.IconDown
	iconCross = messages.IconCross
	iconBang  = messages.IconBang
)

// sessionProcessing reports whether a turn is mid-flight: a prompt is active
// or stream events are arriving.
func (m *Model) sessionProcessing() bool {
	return m.activePromptID != "" || len(m.streamingEvents) > 0
}

// processingMarker is the live spinner glyph shown for in-flight work.
func (m *Model) processingMarker() string {
	return m.spinner.View()
}

// msgInfoStyles wraps the themed per-message info styles for the renderer.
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

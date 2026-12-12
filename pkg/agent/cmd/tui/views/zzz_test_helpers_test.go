package views

import (
	"iter"
	"slices"
	"time"

	"charm.land/bubbles/v2/spinner"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// testRenderModel builds a Model with an in-memory session for view-level
// transcript tests: no runtime, no database, no program loop.
func testRenderModel(events testEvents, tools toolVerbosity, thoughts thoughtVerbosity) *Model {
	root := &Model{
		session:          testSession{events: events},
		subwidth:         80,
		toolVerbosity:    tools,
		thoughtVerbosity: thoughts,
		spinner:          spinner.New(spinner.WithSpinner(spinner.Dot)),
		isDark:           true,
	}
	root.chat = &chatModel{}
	return root
}

type testEvents []*session.Event

func (e testEvents) All() iter.Seq[*session.Event] { return slices.Values(e) }
func (e testEvents) Len() int                      { return len(e) }
func (e testEvents) At(i int) *session.Event       { return e[i] }

type testSession struct {
	events testEvents
}

func (s testSession) ID() string                { return "session" }
func (s testSession) AppName() string           { return "app" }
func (s testSession) UserID() string            { return "user" }
func (s testSession) State() session.State      { return nil }
func (s testSession) Events() session.Events    { return s.events }
func (s testSession) LastUpdateTime() time.Time { return time.Time{} }

func toolContent(role string, part *genai.Part) model.LLMResponse {
	return model.LLMResponse{Content: &genai.Content{Role: role, Parts: []*genai.Part{part}}}
}

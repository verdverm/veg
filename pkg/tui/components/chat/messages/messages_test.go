package messages

// Golden render tests for the message components. One JSON file per component
// lives in testdata and holds several named cases; the goldens are generated
// from it, so the file count stays small and the goldens carry the sweep.
//
// Two things are data and two are options:
//
//   - Data (in the JSON): the events, the call and its response payloads, the
//     width, and the presentation state that is not a choice.
//   - Options (swept here):
//     - tool lifecycle state: pending, running, done, failed, interrupted. Every
//       tool renders differently in each, so every tool fixture sweeps all five.
//     - tool verbosity: compact, preview, full, for any fixture with a tool.
//     - thought verbosity: line, preview, full, for any fixture with a thought.
//
// The cross product of the axes becomes one golden per combination, named from
// the component, the case, and the values. Adding an axis value adds goldens on
// -update without touching this file.
//
// Update with: go test ./pkg/tui/components/chat/messages -update

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// fixtureFile is one component's testdata file.
type fixtureFile struct {
	// Kind is "messages" (cases carry their own events) or "tool" (cases carry
	// a call plus its done and failed response payloads, and the lifecycle
	// states are built from them).
	Kind  string `json:"kind"`
	Width int    `json:"width"`

	// Render selects the entry point: "session" (the default) or "info".
	Render string `json:"render"`

	// Presentation state shared by the file's cases. A case may override any of
	// it, so varying the environment or a cost does not need a second file.
	CurrEnv    string            `json:"curr_env"`
	Spinner    string            `json:"spinner"`
	Processing bool              `json:"processing"`
	Cost       map[string]string `json:"cost"`

	Cases []fixtureCase `json:"cases"`
}

// fixtureCase is one named conversation fragment.
type fixtureCase struct {
	Name string `json:"name"`
	// Width overrides the file width for this case.
	Width int `json:"width"`

	// Info render fields.
	InfoIndex int  `json:"info_index"`
	Complete  bool `json:"complete"`

	// Presentation overrides; nil/empty means use the file's value.
	CurrEnv      string                    `json:"curr_env"`
	Spinner      string                    `json:"spinner"`
	Processing   *bool                     `json:"processing"`
	Cost         map[string]string         `json:"cost"`
	ToolProgress map[string]map[int]string `json:"tool_progress"`

	Summaries map[int]string `json:"summaries"`
	Events    []fixtureEvent `json:"events"`

	// Tool fixtures: the call and the response payloads for the done and failed
	// states. pending, running, and interrupted are built from the call alone.
	Call   *fixtureCall   `json:"call"`
	Done   map[string]any `json:"done"`
	Failed map[string]any `json:"failed"`

	// Contains is asserted on the reference render (state done, every verbosity
	// full): a golden only proves output stopped changing, so an empty render
	// must not become the baseline.
	Contains []string `json:"contains"`
}

// fixtureEvent is a session.Event written for a test.
type fixtureEvent struct {
	ID           string         `json:"id"`
	Author       string         `json:"author"`
	InvocationID string         `json:"invocation_id"`
	Timestamp    string         `json:"timestamp"`
	Interrupted  bool           `json:"interrupted"`
	Partial      bool           `json:"partial"`
	Usage        *fixtureUsage  `json:"usage"`
	State        map[string]any `json:"state"`
	Parts        []fixturePart  `json:"parts"`
}

type fixtureUsage struct {
	Prompt     int `json:"prompt"`
	Candidates int `json:"candidates"`
	Cached     int `json:"cached"`
}

// fixturePart is one content part: text, a thought, a call, or a response.
type fixturePart struct {
	Text     string           `json:"text"`
	Thought  bool             `json:"thought"`
	Call     *fixtureCall     `json:"call"`
	Response *fixtureResponse `json:"response"`
}

type fixtureCall struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

type fixtureResponse struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

// --- sweep axes ------------------------------------------------------------

type axisValue struct {
	name  string
	tool  ToolVerbosity
	thgt  ThoughtVerbosity
	state string
}

type axis struct {
	name   string
	values []axisValue
}

// option is one point of a sweep: the chosen value per axis name.
type option map[string]axisValue

func stateAxis() axis {
	return axis{name: "state", values: []axisValue{
		{name: "pending", state: "pending"},
		{name: "running", state: "running"},
		{name: "done", state: "done"},
		{name: "failed", state: "failed"},
		{name: "interrupted", state: "interrupted"},
	}}
}

func toolAxis() axis {
	return axis{name: "tool", values: []axisValue{
		{name: "compact", tool: ToolVerbosityCompact},
		{name: "preview", tool: ToolVerbosityPreview},
		{name: "full", tool: ToolVerbosityFull},
	}}
}

func thoughtAxis() axis {
	return axis{name: "thought", values: []axisValue{
		{name: "line", thgt: ThoughtVerbosityLine},
		{name: "preview", thgt: ThoughtVerbosityPreview},
		{name: "full", thgt: ThoughtVerbosityFull},
	}}
}

// axes declares which options the case exercises: every tool sweeps its
// lifecycle states, tool verbosity applies whenever a tool renders, and thought
// verbosity whenever a thought renders.
func (ff fixtureFile) axes(c fixtureCase) []axis {
	if ff.Kind == "tool" {
		return []axis{stateAxis(), toolAxis()}
	}
	var out []axis
	hasTool, hasThought := false, false
	for _, e := range c.Events {
		for _, p := range e.Parts {
			if p.Call != nil || p.Response != nil {
				hasTool = true
			}
			if p.Thought {
				hasThought = true
			}
		}
	}
	if hasTool {
		out = append(out, toolAxis())
	}
	if hasThought {
		out = append(out, thoughtAxis())
	}
	return out
}

func options(axes []axis) []option {
	out := []option{{}}
	for _, a := range axes {
		next := make([]option, 0, len(out)*len(a.values))
		for _, o := range out {
			for _, v := range a.values {
				combined := make(option, len(o)+1)
				for k, prev := range o {
					combined[k] = prev
				}
				combined[a.name] = v
				next = append(next, combined)
			}
		}
		out = next
	}
	return out
}

func goldenName(file, caseName string, axes []axis, o option) string {
	parts := []string{file, caseName}
	for _, a := range axes {
		parts = append(parts, o[a.name].name)
	}
	return strings.Join(parts, "_")
}

// --- loading ---------------------------------------------------------------

type loadedFile struct {
	name string
	ff   fixtureFile
}

func loadFixtures(t *testing.T) []loadedFile {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("testdata", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no fixtures in testdata; nothing would be covered")
	}
	sort.Strings(files)

	out := make([]loadedFile, 0, len(files))
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var ff fixtureFile
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&ff); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if len(ff.Cases) == 0 {
			t.Fatalf("%s: no cases", file)
		}
		if ff.Width == 0 {
			ff.Width = 60
		}
		out = append(out, loadedFile{name: strings.TrimSuffix(filepath.Base(file), ".json"), ff: ff})
	}
	return out
}

func TestMessageComponentGoldens(t *testing.T) {
	for _, lf := range loadFixtures(t) {
		for _, c := range lf.ff.Cases {
			axes := lf.ff.axes(c)
			for _, o := range options(axes) {
				name := goldenName(lf.name, c.Name, axes, o)
				t.Run(name, func(t *testing.T) {
					content := goldentest.Normalize(lf.ff.render(t, c, o))
					if isReference(axes, o) {
						for _, want := range c.Contains {
							if !strings.Contains(content, want) {
								t.Errorf("%s is missing %q — the fixture did not render:\n%s", name, want, content)
							}
						}
					}
					goldentest.RequireEqual(t, name, content)
				})
			}
		}
	}
}

// isReference reports whether this option point is the reference render that
// contains is asserted against: the completed state, every verbosity full.
func isReference(axes []axis, o option) bool {
	for _, a := range axes {
		switch a.name {
		case "state":
			if o["state"].state != "done" {
				return false
			}
		case "tool":
			if o["tool"].tool != ToolVerbosityFull {
				return false
			}
		case "thought":
			if o["thought"].thgt != ThoughtVerbosityFull {
				return false
			}
		}
	}
	return true
}

// TestAxisValuesChangeRendering keeps the sweep honest: every pair of values on
// an axis has to differ for some case, or those goldens record the same render
// twice under two names and the axis tests nothing.
func TestAxisValuesChangeRendering(t *testing.T) {
	files := loadFixtures(t)
	for _, a := range []axis{stateAxis(), toolAxis(), thoughtAxis()} {
		for x := range a.values {
			for y := x + 1; y < len(a.values); y++ {
				aName, bName := a.values[x].name, a.values[y].name
				differs := false
				for _, lf := range files {
					for _, c := range lf.ff.Cases {
						axes := lf.ff.axes(c)
						sweep := false
						for _, ax := range axes {
							if ax.name == a.name {
								sweep = true
							}
						}
						if !sweep {
							continue
						}
						withValue := func(v axisValue) string {
							o := option{}
							for _, ax := range axes {
								o[ax.name] = ax.values[len(ax.values)-1]
							}
							o[a.name] = v
							return lf.ff.render(t, c, o)
						}
						if withValue(a.values[x]) != withValue(a.values[y]) {
							differs = true
						}
					}
				}
				if !differs {
					t.Errorf("axis %q: %q and %q render identically in every case: the axis tests nothing", a.name, aName, bName)
				}
			}
		}
	}
}

// --- rendering -------------------------------------------------------------

// render produces the lines for one option point.
func (ff fixtureFile) render(t *testing.T, c fixtureCase, o option) string {
	t.Helper()

	width := ff.Width
	if c.Width > 0 {
		width = c.Width
	}

	var (
		events      []*session.Event
		toolVerb    = ToolVerbosityFull
		thoughtVerb = ThoughtVerbosityFull
		progress    map[string]map[int]string
		err         error
	)
	if v, ok := o["tool"]; ok {
		toolVerb = v.tool
	}
	if v, ok := o["thought"]; ok {
		thoughtVerb = v.thgt
	}

	processing := ff.processing(c)
	spinner := firstNonEmpty(c.Spinner, ff.Spinner)
	if ff.Kind == "tool" {
		state := o["state"].state
		events, err = toolCaseEvents(c, state)
		progress = c.ToolProgress
		// A pending call is static; a running one has the spinner on and its
		// progress reported, which is what a live tool call actually shows.
		if state == "running" {
			processing = true
			if spinner == "" {
				spinner = "⠋"
			}
			if progress == nil && c.Call != nil {
				progress = map[string]map[int]string{c.Call.ID: {0: "running"}}
			}
		} else {
			processing = false
		}
	} else {
		events, err = c.events()
		progress = c.ToolProgress
	}
	if err != nil {
		t.Fatal(err)
	}

	d := Deps{
		Theme:            core.DefaultTheme(),
		CurrEnv:          firstNonEmpty(c.CurrEnv, ff.CurrEnv),
		Spinner:          spinner,
		Processing:       processing,
		Cost:             firstCost(c.Cost, ff.Cost),
		ToolProgress:     progress,
		ToolVerbosity:    toolVerb,
		ThoughtVerbosity: thoughtVerb,
	}
	if ff.Render == "info" {
		return AgentMessageInfo(d, events, c.InfoIndex, c.Complete)
	}
	s := NewSession()
	lines := s.View(SessionContext{
		Events: events, Deps: d, Width: width,
		Processing: d.Processing, Summaries: c.Summaries,
	})
	return strings.Join(lines, "\n")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func firstCost(values ...map[string]string) map[string]string {
	for _, v := range values {
		if len(v) > 0 {
			return v
		}
	}
	return nil
}

func (ff fixtureFile) processing(c fixtureCase) bool {
	if c.Processing != nil {
		return *c.Processing
	}
	return ff.Processing
}

// toolCaseEvents builds the conversation for one lifecycle state from the
// case's call and its done and failed payloads.
func toolCaseEvents(c fixtureCase, state string) ([]*session.Event, error) {
	if c.Call == nil {
		return nil, nil
	}
	call := &genai.FunctionCall{ID: c.Call.ID, Name: c.Call.Name, Args: c.Call.Args}

	callEvent := &session.Event{
		ID: "e1", Author: "agent", InvocationID: "inv-1", Timestamp: baseTime(),
		LLMResponse: model.LLMResponse{
			Content:     &genai.Content{Parts: []*genai.Part{{FunctionCall: call}}},
			Interrupted: state == "interrupted",
		},
	}

	switch state {
	case "done":
		return []*session.Event{callEvent, responseEvent(c.Call, c.Done)}, nil
	case "failed":
		return []*session.Event{callEvent, responseEvent(c.Call, c.Failed)}, nil
	default: // pending, running, interrupted
		return []*session.Event{callEvent}, nil
	}
}

func responseEvent(call *fixtureCall, payload map[string]any) *session.Event {
	return &session.Event{
		ID: "e2", Author: "user", InvocationID: "inv-1", Timestamp: baseTime().Add(time.Second),
		LLMResponse: model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{{
			FunctionResponse: &genai.FunctionResponse{ID: call.ID, Name: call.Name, Response: payload},
		}}}},
	}
}

func baseTime() time.Time {
	return time.Date(2025, 3, 4, 3, 4, 0, 0, time.UTC)
}

// events converts the case's events into the ADK events the renderers consume.
func (c fixtureCase) events() ([]*session.Event, error) {
	out := make([]*session.Event, 0, len(c.Events))
	for i, fe := range c.Events {
		ts := baseTime().Add(time.Duration(i) * time.Second)
		if fe.Timestamp != "" {
			parsed, err := time.Parse(time.RFC3339, fe.Timestamp)
			if err != nil {
				return nil, err
			}
			ts = parsed
		}
		id := fe.ID
		if id == "" {
			id = "e" + strconv.Itoa(i+1)
		}
		inv := fe.InvocationID
		if inv == "" {
			inv = "inv-1"
		}
		var parts []*genai.Part
		for _, fp := range fe.Parts {
			p := &genai.Part{Text: fp.Text, Thought: fp.Thought}
			if fp.Call != nil {
				p.FunctionCall = &genai.FunctionCall{ID: fp.Call.ID, Name: fp.Call.Name, Args: fp.Call.Args}
			}
			if fp.Response != nil {
				p.FunctionResponse = &genai.FunctionResponse{ID: fp.Response.ID, Name: fp.Response.Name, Response: fp.Response.Response}
			}
			parts = append(parts, p)
		}
		evt := &session.Event{
			ID: id, Author: fe.Author, InvocationID: inv, Timestamp: ts,
			Actions: session.EventActions{StateDelta: fe.State},
			LLMResponse: model.LLMResponse{
				Content: &genai.Content{Parts: parts},
				Partial: fe.Partial, Interrupted: fe.Interrupted,
			},
		}
		if fe.Usage != nil {
			evt.UsageMetadata = &genai.GenerateContentResponseUsageMetadata{
				PromptTokenCount:        int32(fe.Usage.Prompt),
				CandidatesTokenCount:    int32(fe.Usage.Candidates),
				CachedContentTokenCount: int32(fe.Usage.Cached),
			}
		}
		out = append(out, evt)
	}
	return out, nil
}

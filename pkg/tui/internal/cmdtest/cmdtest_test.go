package cmdtest

// The driver is the thing every other TUI test trusts, so it is tested on its
// own: a driver that silently dropped a BatchMsg is how an empty table became a
// passing golden. These assert the shapes Bubble Tea actually produces.

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// recorder is the model under test: it records what Update saw and replays a
// queued command per message.
type recorder struct {
	seen []string
	cmds []tea.Cmd
	view int
}

func (r *recorder) Init() tea.Cmd { return nil }

func (r *recorder) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case labelMsg:
		r.seen = append(r.seen, m.text)
	default:
		r.seen = append(r.seen, "unexpected")
	}
	if len(r.cmds) > 0 {
		cmd := r.cmds[0]
		r.cmds = r.cmds[1:]
		return r, cmd
	}
	return r, nil
}

func (r *recorder) View() tea.View { r.view++; return tea.NewView("") }

type labelMsg struct{ text string }

func emit(text string) tea.Cmd {
	return func() tea.Msg { return labelMsg{text: text} }
}

func TestBatchIsExpanded(t *testing.T) {
	// tea.Batch produces a tea.BatchMsg ([]tea.Cmd underneath), never a
	// []tea.Msg. Expanding it is the driver's main job.
	r := &recorder{}
	RunCmd(t, r, tea.Batch(emit("a"), emit("b"), emit("c")))

	want := []string{"a", "b", "c"}
	if len(r.seen) != len(want) {
		t.Fatalf("saw %v, want %v", r.seen, want)
	}
	for i, text := range want {
		if r.seen[i] != text {
			t.Errorf("seen[%d] = %q, want %q", i, r.seen[i], text)
		}
	}
}

func TestSequenceIsExpandedInOrder(t *testing.T) {
	// tea.Sequence returns the unexported sequenceMsg. This is what the
	// reflection path exists for, and ordering is its contract.
	r := &recorder{}
	RunCmd(t, r, tea.Sequence(emit("first"), emit("second"), emit("third")))

	want := []string{"first", "second", "third"}
	if len(r.seen) != len(want) {
		t.Fatalf("saw %v, want %v", r.seen, want)
	}
	for i, text := range want {
		if r.seen[i] != text {
			t.Errorf("seen[%d] = %q, want %q", i, r.seen[i], text)
		}
	}
}

func TestNestedAndNilCommands(t *testing.T) {
	// compactCmds drops nils and returns a lone command directly, so a real
	// chain is a mixture of shapes several levels deep — exactly what the runtime
	// emits (Sequence(show, relayout) where show is a page Init returning Batch).
	r := &recorder{}
	RunCmd(t, r, tea.Sequence(
		nil,
		tea.Batch(nil, emit("outer"), tea.Batch(emit("inner"))),
	))

	want := []string{"outer", "inner"}
	if len(r.seen) != len(want) {
		t.Fatalf("saw %v, want %v", r.seen, want)
	}
	for i, text := range want {
		if r.seen[i] != text {
			t.Errorf("seen[%d] = %q, want %q", i, r.seen[i], text)
		}
	}
}

func TestChainFromReturnedCommands(t *testing.T) {
	// A command returned by Update (not passed to Run) has to resolve too:
	// that is how a dialog's Enter closes a dialog.
	r := &recorder{cmds: []tea.Cmd{
		tea.Sequence(emit("a"), emit("b")),
	}}
	Run(t, r, labelMsg{text: "start"})

	want := []string{"start", "a", "b"}
	if len(r.seen) != len(want) {
		t.Fatalf("saw %v, want %v", r.seen, want)
	}
}

// failingTB is a testing.TB that captures Fatalf instead of failing the test.
// A driver that gives up quietly is the failure mode being tested for, so these
// cases need to observe a Fatalf that would otherwise end the test.
//
// Fatalf has to stop execution, because that is what a real *testing.T does
// (runtime.Goexit). Returning here would let a runaway chain keep recursing and
// the depth guard would never be reached.
type failingTB struct {
	testing.TB
	fatal string
}

type fatalPanic struct{}

func (f *failingTB) Helper() {}

func (f *failingTB) Fatalf(format string, _ ...any) {
	f.fatal = format
	panic(fatalPanic{})
}

// drive runs fn with the fake TB, swallowing the Fatalf panic. Any other panic
// is a real failure and re-panics.
func (f *failingTB) drive(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(fatalPanic); !ok {
				panic(r)
			}
		}
	}()
	fn()
}

func TestCommandAsMessageFails(t *testing.T) {
	// A tea.Cmd that arrives as an ordinary message is never run by Bubble Tea.
	// This is precisely the list-dialog bug: it must fail, not be forwarded to a
	// page where nothing matches it.
	inner := func() tea.Msg { return labelMsg{text: "never run"} }
	outer := func() tea.Msg { return inner }

	r := &recorder{}
	tb := &failingTB{}
	tb.drive(t, func() { RunCmd(tb, r, outer) })

	if tb.fatal == "" {
		t.Fatal("a command delivered as a message was accepted silently")
	}
	if len(r.seen) != 0 {
		t.Errorf("the message reached Update anyway: %v", r.seen)
	}
}

func TestRunawayChainFails(t *testing.T) {
	// A mis-wired command that re-emits itself must fail rather than spin.
	var self tea.Cmd
	self = func() tea.Msg { return tea.BatchMsg{self} }

	r := &recorder{}
	tb := &failingTB{}
	tb.drive(t, func() { RunCmd(tb, r, self) })

	if tb.fatal == "" {
		t.Fatal("an infinitely recursive chain was accepted silently")
	}
}

func TestInitRunResolvesInitCommand(t *testing.T) {
	r := &initRecorder{}
	InitRun(t, r)
	if !r.resolved {
		t.Fatal("InitRun did not resolve the command Init returned")
	}
}

type initRecorder struct{ resolved bool }

func (r *initRecorder) Init() tea.Cmd {
	return tea.Batch(func() tea.Msg {
		r.resolved = true
		return nil
	})
}

func (r *initRecorder) Update(tea.Msg) (tea.Model, tea.Cmd) { return r, nil }
func (r *initRecorder) View() tea.View                      { return tea.NewView("") }

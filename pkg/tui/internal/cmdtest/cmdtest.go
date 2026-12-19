// Package cmdtest resolves the command chain a tea.Model returns, which is the
// one part of Bubble Tea a direct Update driver cannot get right by accident.
//
// Both shapes a command can return have to be walked, and neither is a
// []tea.Msg:
//
//   - tea.Batch returns a tea.BatchMsg, whose underlying type is []tea.Cmd
//   - tea.Sequence returns the unexported sequenceMsg, also []tea.Cmd
//   - compactCmds returns a lone command directly, so a chain nests
//
// Driven by hand, both must be expanded into their component commands and each
// one run, or every async page renders empty and the whole batch is silently
// dropped. See .extern/charm/bubbletea/commands.go.
//
// sequenceMsg is unexported, so reaching its elements needs reflection. That is
// the only reason this package exists: a test that claims to drive a runtime must
// execute the commands a runtime returns. Anything it cannot classify is a
// failure rather than a message quietly forwarded to a page.
package cmdtest

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// maxDepth bounds the chain. A mis-wired command that re-emits itself fails the
// test instead of spinning, and a legitimate page flow (nav → show → relayout,
// then a load) is nowhere near this deep.
const maxDepth = 32

// Run drives msgs, then each returned command chain, then whatever those
// return. It fails the test on a command that never terminates or on a command
// handed back as a message, which is how a broken selection path shows up as a
// failure instead of as nothing happening.
func Run(tb testing.TB, a tea.Model, msgs ...tea.Msg) {
	tb.Helper()

	for _, msg := range msgs {
		tb.Helper()
		_, cmd := a.Update(msg)
		resolve(tb, a, cmd, 1)
	}
}

// RunCmd drives one command the way the program would, without a message first.
// Driving a tea.Batch or tea.Sequence value needs this: both are Cmds, so they
// are not valid arguments to Run.
func RunCmd(tb testing.TB, a tea.Model, cmd tea.Cmd) {
	tb.Helper()
	resolve(tb, a, cmd, 1)
}

// InitRun drives Init and drains the resulting chain: the state a page reaches
// after its own loading commands, which is what a golden has to capture.
func InitRun(tb testing.TB, a tea.Model) {
	tb.Helper()
	resolve(tb, a, a.Init(), 1)
}

// Once runs one message without touching the returned command. For the tests
// that assert on the command itself, e.g. that a quit key returns QuitMsg.
func Once(tb testing.TB, a tea.Model, msg tea.Msg) tea.Cmd {
	tb.Helper()
	_, cmd := a.Update(msg)
	return cmd
}

func resolve(tb testing.TB, a tea.Model, cmd tea.Cmd, depth int) {
	tb.Helper()
	if cmd == nil {
		return
	}
	if depth > maxDepth {
		tb.Fatalf("command chain exceeded depth %d; a command is re-emitting itself", maxDepth)
	}

	msg := cmd()
	if msg == nil {
		return
	}

	// A command delivered as a message is the bug this driver exists to catch:
	// Bubble Tea never runs a func value that arrives as input.
	if reflect.ValueOf(msg).Kind() == reflect.Func {
		tb.Fatalf("%T arrived as a message instead of being run", msg)
		return
	}

	switch out := msg.(type) {
	case tea.BatchMsg:
		// Batch makes no ordering promise upstream. Running them in order here
		// is for determinism, and asserts nothing about concurrency.
		for _, c := range out {
			tb.Helper()
			resolve(tb, a, c, depth+1)
		}
		return
	}

	if cmds, ok := sequence(msg); ok {
		// Sequence is ordered, so this loop is what preserves its contract.
		for _, c := range cmds {
			tb.Helper()
			resolve(tb, a, c, depth+1)
		}
		return
	}

	_, next := a.Update(msg)
	resolve(tb, a, next, depth+1)
}

// sequence extracts the commands from the unexported sequenceMsg that
// tea.Sequence returns. Its underlying type is []tea.Cmd, which is also true of
// tea.BatchMsg — already matched above, so a slice of funcs landing here is a
// sequence.
func sequence(msg tea.Msg) ([]tea.Cmd, bool) {
	v := reflect.ValueOf(msg)
	if v.Kind() != reflect.Slice || v.Type().Elem().Kind() != reflect.Func {
		return nil, false
	}

	cmds := make([]tea.Cmd, 0, v.Len())
	for i := 0; i < v.Len(); i++ {
		cmd, ok := v.Index(i).Interface().(tea.Cmd)
		if !ok {
			return nil, false
		}
		cmds = append(cmds, cmd)
	}
	return cmds, true
}

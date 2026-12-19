package flex_test

import (
	"fmt"

	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/components/flex"
)

// The runtime from the TUI sketch: a fixed header, a flexible page, and a fixed
// status bar. The flexible middle gets every row the fixed rows leave behind.
func Example_runtimeColumn() {
	page := flex.Column(
		flex.Text("veg ▸ home"),
		flex.Text("hello"),
		flex.Text("q quit"),
	)
	page.Children[0].Fixed(0, 1)
	page.Children[1].Flex = 1
	page.Children[2].Fixed(0, 1)

	fmt.Println(flex.Render(page, 12, 4))
	// Output:
	// veg ▸ home
	// hello
	//
	// q quit
}

// The chat page: chat history flexes, activity is a single row, and the input
// and session info have explicit heights. The chat history takes every row the
// fixed children leave behind.
func Example_chatColumn() {
	chat := flex.Column(
		flex.Text("chat history").WithFlex(1),
		flex.Text("activity").Fixed(0, 1),
		flex.Text("input").Fixed(0, 2),
		flex.Text("session info").Fixed(0, 1),
	)

	fmt.Println(flex.Render(chat, 20, 6))
	// Output:
	// chat history
	//
	// activity
	// input
	//
	// session info
}

// An explorer is a row inside the runtime's flexible body: a fixed tree column, a
// flexible content column, and a title above the content.
func Example_nestedRowInColumn() {
	explorer := flex.Column(
		flex.Text("header").Fixed(0, 1),
		flex.Row(
			flex.Text("tree").Fixed(8, 0),
			flex.Column(
				flex.Text("title").Fixed(0, 1),
				flex.Text("content").WithFlex(1),
			).WithFlex(1),
		).WithFlex(1),
		flex.Text("status").Fixed(0, 1),
	)

	fmt.Println(flex.Render(explorer, 24, 5))
	// Output:
	// header
	// tree    title
	//         content
	//
	// status
}

// A message header: a fixed-width rail, a flexible body, and a right-aligned
// action group. Justify pushes the action group to the end of the row.
func Example_justifyBetween() {
	actions := flex.Row(flex.Text("copy"), flex.Text("retry"))
	actions.Gap = 1
	actions.Justify = flex.JustifyEnd

	header := flex.Row(
		flex.Text(">").Fixed(2, 0),
		flex.Text("assistant").WithFlex(1),
		actions,
	)

	fmt.Println(flex.Render(header, 30, 1))
	// Output:
	// > assistant         copy retry
}

// Align centers small children inside a tall row, which is how a status pill
// or a badge sits on a sidebar line without hand-counting rows.
func Example_alignCenter() {
	row := flex.Row(flex.Text("ok").Fixed(4, 1))
	row.Align = flex.AlignCenter

	fmt.Println(flex.Render(row, 8, 3))
	// Output:
	//
	// ok
	//
}

// Styled content keeps its style through clipping and padding: flex measures
// cells with ANSI escapes stripped, and never re-parses the strings it lays
// out.
func Example_styledContent() {
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000"))
	row := flex.Row(flex.Text(red.Render("hello")))

	out := flex.Render(row, 8, 1)
	fmt.Println(out == red.Render("hello"))
	// Output:
	// true
}

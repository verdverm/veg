package flex_test

import (
	"fmt"

	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/components/flex"
)

func ExampleBox_View() {
	box := flex.New(flex.DirColumn,
		lipgloss.NewLayer(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Width(12).Render("veg home")),
		lipgloss.NewLayer(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Width(12).Render("q quit")),
	)
	box.SetSize(12, 6)
	fmt.Println(box.View())
	// Output:
	// ╭──────────╮
	// │veg home  │
	// ╰──────────╯
	// ╭──────────╮
	// │q quit    │
	// ╰──────────╯
}

func ExampleArrange() {
	left := lipgloss.NewLayer(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Render("tree"))
	right := lipgloss.NewLayer(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Render("content"))
	box := flex.New(flex.DirRow, left, right)
	flex.Arrange(box, 16, 3)
	box.SetSize(16, 3)
	fmt.Println(left.GetX(), left.GetY())
	fmt.Println(right.GetX(), right.GetY())
	fmt.Println(box.View())
	// Output:
	// 0 0
	// 6 0
	// ╭────╮╭───────╮
	// │tree││content│
	// ╰────╯╰───────╯
}

func ExampleBox_alignCenter() {
	box := flex.New(flex.DirRow,
		lipgloss.NewLayer(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Render("ok")),
	)
	box.Align = flex.AlignCenter
	box.SetSize(4, 3)
	fmt.Println(box.View())
	// Output:
	// ╭──╮
	// │ok│
	// ╰──╯
}

func ExampleBox_styledContent() {
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000"))
	content := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Render(red.Render("hello"))
	box := flex.New(flex.DirRow, lipgloss.NewLayer(content))
	box.SetSize(lipgloss.Size(content))
	fmt.Println(box.View() == content)
	// Output:
	// true
}

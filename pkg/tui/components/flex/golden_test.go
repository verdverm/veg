package flex

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
)

// Every visible fixture is a bordered lipgloss layer. Flex measures and
// positions these layers directly. A Box hands its layer tree up; the root owns
// the single compositor that renders it, which is what render stands in for.
func borderedRender(root *Box, w, h int) string {
	root.SetSize(w, h)
	return bordered(render(root), w+2, h+2)
}

func cell(content string, w, h int) *lipgloss.Layer {
	return lipgloss.NewLayer(bordered(content, w, h))
}

func composed(box *Box) *lipgloss.Layer {
	return lipgloss.NewLayer(render(box))
}

// render composes a Box's layer tree the way a root view does: one compositor
// over the whole frame, clipped to the box's own extent. The box itself owns no
// canvas and no compositor; this helper stands in for the root that does.
func render(box *Box) string {
	if box == nil || len(box.Children) == 0 {
		return ""
	}
	w, h := box.size(true), box.size(false)
	if w <= 0 || h <= 0 {
		return ""
	}
	canvas := lipgloss.NewCanvas(w, h)
	canvas.Compose(lipgloss.NewCompositor(box.Layers()...))
	return canvas.Render()
}

func label(content string) *lipgloss.Layer {
	return lipgloss.NewLayer(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Render(content))
}

func bordered(content string, w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	if w < 2 || h < 2 {
		return strings.Join(contentLines(content, w, h), "\n")
	}
	inner := contentLines(content, w-2, h-2)
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		Width(w).Height(h).
		Render(strings.Join(inner, "\n"))
}

func contentLines(content string, w, h int) []string {
	lines := make([]string, h)
	src := strings.Split(content, "\n")
	for i := range lines {
		line := ""
		if i < len(src) {
			line = src[i]
		}
		lines[i] = padLine(ansi.Truncate(line, max(0, w), ""), max(0, w))
	}
	return lines
}

func layerOf(child any) *lipgloss.Layer {
	if layer, ok := child.(*lipgloss.Layer); ok {
		return layer
	}
	return lipgloss.NewLayer("")
}

func layersOf(children ...any) []*lipgloss.Layer {
	layers := make([]*lipgloss.Layer, 0, len(children))
	for _, child := range children {
		if layer := layerOf(child); layer != nil {
			layers = append(layers, layer)
		}
	}
	return layers
}

func flexChild(child *lipgloss.Layer, flex int) *Box {
	return &Box{Children: []any{child}, Flex: flex}
}

func lipglossWidth(layer *lipgloss.Layer) int  { return lipgloss.Width(layer.GetContent()) }
func lipglossHeight(layer *lipgloss.Layer) int { return lipgloss.Height(layer.GetContent()) }

func padLine(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-ansi.StringWidth(s)))
}

func TestBorderedFrameFills(t *testing.T) {
	root := New(DirColumn,
		cell("veg ▸ home", 28, 3),
		cell("page", 28, 7),
		cell("q quit", 28, 3),
	)
	goldentest.RequireEqual(t, "frame", borderedRender(root, 28, 13))
}

func TestBorderedDirections(t *testing.T) {
	row := New(DirRow, cell("fixed", 10, 3), cell("flex", 14, 3))
	goldentest.RequireEqual(t, "direction_row", borderedRender(row, 24, 3))

	col := New(DirColumn, cell("fixed", 14, 3), cell("flex", 14, 5))
	goldentest.RequireEqual(t, "direction_column", borderedRender(col, 14, 8))
}

func TestBorderedFlexSharesAreVisible(t *testing.T) {
	root := New(DirRow, cell("one", 8, 5), cell("two", 16, 5), cell("three", 8, 5))
	goldentest.RequireEqual(t, "flex_shares", borderedRender(root, 32, 5))
}

func TestBorderedJustify(t *testing.T) {
	for _, tc := range []struct {
		name string
		j    Justify
	}{
		{"start", JustifyStart},
		{"between", JustifyBetween},
		{"center", JustifyCenter},
		{"end", JustifyEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// 24 wide against children of 8+7 leaves 9 cells of free space, so
			// each justify mode lands the children somewhere different.
			root := New(DirRow, cell("left", 8, 3), cell("right", 7, 3))
			root.Justify = tc.j
			goldentest.RequireEqual(t, "justify_"+tc.name, borderedRender(root, 24, 3))
		})
	}
}

func TestBorderedGap(t *testing.T) {
	row := New(DirRow, cell("left", 8, 3), cell("right", 7, 3))
	row.Gap = 2
	goldentest.RequireEqual(t, "row_gap2", borderedRender(row, 30, 3))

	col := New(DirColumn, cell("top", 16, 3), cell("bottom", 16, 6))
	col.Gap = 2
	goldentest.RequireEqual(t, "column_gap", borderedRender(col, 16, 11))
}

func TestBorderedCrossAlign(t *testing.T) {
	for _, tc := range []struct {
		name string
		a    Align
	}{
		{"stretch", AlignStretch},
		{"start", AlignStart},
		{"center", AlignCenter},
		{"end", AlignEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := New(DirRow, cell("a\na\na", 4, 3), cell("b", 4, 3))
			root.Align = tc.a
			goldentest.RequireEqual(t, "cross_align_"+tc.name, borderedRender(root, 22, 6))
		})
	}
}

func TestBorderedNestedDirections(t *testing.T) {
	deep := New(DirRow, cell("deep", 8, 3))
	stack := New(DirColumn, composed(deep), cell("stacked", 14, 3))
	side := New(DirRow, composed(stack), cell("side", 20, 6))
	root := New(DirColumn, composed(side), cell("footer", 34, 3))
	goldentest.RequireEqual(t, "nested_directions", borderedRender(root, 34, 13))
}

func TestBorderedAutoSizedLabels(t *testing.T) {
	rows := []*Box{
		New(DirRow, cell("agent", 9, 3), cell("planner", 25, 3)),
		New(DirRow, cell("model name", 13, 3), cell("glm-5.3", 21, 3)),
		New(DirRow, cell("env", 9, 3), cell("debian13", 25, 3)),
	}
	// Compose each row before putting it in the page.
	root := New(DirColumn)
	for _, row := range rows {
		row.SetSize(34, 3)
		root.Children = append(root.Children, composed(row))
	}
	goldentest.RequireEqual(t, "labels", borderedRender(root, 34, 9))
}

func TestBorderedEmptyIsNotMissing(t *testing.T) {
	root := New(DirColumn, cell("", 20, 3))
	goldentest.RequireEqual(t, "empty_vs_missing", borderedRender(root, 20, 3))
}

func TestBorderedContentClips(t *testing.T) {
	root := New(DirColumn,
		cell("a very long line that does not fit", 12, 4),
		cell("one\ntwo\nthree\nfour\nfive", 12, 3),
	)
	golden := borderedRender(root, 12, 7)
	goldentest.RequireEqual(t, "clip", golden)
	for i, width := range lineWidths(golden) {
		if width > 14 {
			t.Errorf("line %d width = %d, want at most 12", i, width)
		}
	}
	if strings.Contains(golden, "not fit") {
		t.Error("clipped text appears in the render")
	}
}

func TestBorderedOverflowClips(t *testing.T) {
	root := New(DirColumn, cell("header", 18, 3), cell("body", 0, 0), cell("status", 18, 3))
	golden := borderedRender(root, 18, 5)
	goldentest.RequireEqual(t, "overflow", golden)
	for i, width := range lineWidths(golden) {
		if width > 20 {
			t.Errorf("line %d width = %d, want at most 18", i, width)
		}
	}
	if strings.Contains(golden, "body") {
		t.Error("zero-sized body appears in the render")
	}
}

func TestBorderedRowOverflow(t *testing.T) {
	root := New(DirRow, cell("tree", 14, 3), cell("content", 20, 3))
	golden := borderedRender(root, 24, 3)
	goldentest.RequireEqual(t, "row_overflow", golden)
	// SetSize constrains positions and the canvas clips overflowing layers.
	for i, width := range lineWidths(golden) {
		if width > 26 {
			t.Errorf("line %d width = %d, want at most 24", i, width)
		}
	}
}

func TestBorderedSmallAreas(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"tight", 12, 4},
		{"tiny", 6, 3},
		{"degenerate", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := New(DirColumn, cell("body", tc.w, tc.h))
			goldentest.RequireEqual(t, "small_"+tc.name, borderedRender(root, tc.w, tc.h))
		})
	}
}

func TestBorderedZeroAreasRenderNothing(t *testing.T) {
	for _, area := range [][2]int{{0, 0}, {6, 0}, {0, 2}} {
		root := New(DirColumn, cell("hi", area[0], area[1]))
		if got := borderedRender(root, area[0], area[1]); got != bordered("", area[0]+2, area[1]+2) {
			t.Errorf("area %v rendered %q, want empty", area, got)
		}
	}

	root := New(DirRow, cell("gone", 4, 3), cell("kept", 0, 0))
	goldentest.RequireEqual(t, "child_outside_area", borderedRender(root, 4, 3))
}

func TestBorderedChatPage(t *testing.T) {
	chat := New(DirColumn,
		cell("chat history", 36, 6),
		cell("activity", 36, 3),
		cell("input", 36, 4),
		cell("session info", 36, 3),
	)
	goldentest.RequireEqual(t, "chat", borderedRender(chat, 36, 16))
}

func TestBorderedChatListElements(t *testing.T) {
	element := func(rail, who, meta, body string) *lipgloss.Layer {
		actions := New(DirRow, cell("copy", 6, 3), cell("retry", 7, 3))
		actions.Gap = 1
		actions.Justify = JustifyEnd
		actions.SetSize(14, 3)
		metaRow := New(DirRow, cell(who, 9, 3), cell(meta, 27, 3), composed(actions))
		metaRow.Gap = 1
		metaRow.SetSize(55, 3)
		bodyCol := New(DirColumn, composed(metaRow), cell(body, 53, 4))
		bodyCol.SetSize(53, 7)
		el := New(DirRow, cell(rail, 5, 7), composed(bodyCol))
		el.SetSize(58, 7)
		return composed(el)
	}
	list := New(DirColumn,
		element("›", "user", "03:04", "add borders so the tests read"),
		element("$", "agent", "03:04  ·  $0.0042", "every leaf gets a box"),
	)
	list.Gap = 1
	list.SetSize(58, 15)
	content := New(DirColumn,
		composed(list),
		cell("input", 58, 3),
		cell("session info", 58, 3),
	)
	content.Gap = 1
	content.SetSize(58, 25)
	page := New(DirColumn,
		cell("veg ▸ agent chat", 58, 3),
		composed(content),
		cell("q quit", 58, 3),
	)
	goldentest.RequireEqual(t, "chat_list", borderedRender(page, 58, 32))
}

func TestBorderedMessageThread(t *testing.T) {
	message := func(rail, who, meta, body string) *lipgloss.Layer {
		actions := New(DirRow, cell("copy", 6, 3), cell("retry", 7, 3))
		actions.Gap = 1
		actions.Justify = JustifyEnd
		actions.SetSize(14, 3)
		metaRow := New(DirRow, cell(who, 9, 3), cell(meta, 29, 3), composed(actions))
		metaRow.Gap = 1
		metaRow.SetSize(55, 3)
		col := New(DirColumn, composed(metaRow), cell(body, 55, 3))
		col.SetSize(55, 6)
		msg := New(DirRow, cell(rail, 5, 6), composed(col))
		msg.SetSize(60, 6)
		return composed(msg)
	}
	tool := New(DirColumn, cell("tool fs_read", 60, 3), cell("pkg/tui/components/flex/box.go", 60, 3))
	tool.SetSize(60, 6)
	thread := New(DirColumn,
		message("›", "user", "03:04", "add borders so the tests read"),
		message("$", "agent", "03:04  ·  $0.0042", "every leaf gets a box"),
		composed(tool),
		cell("input", 60, 3),
	)
	thread.Gap = 1
	goldentest.RequireEqual(t, "message_thread", borderedRender(thread, 60, 24))
}

func TestBorderedJustifyBetween(t *testing.T) {
	actions := New(DirRow, cell("copy", 6, 3), cell("retry", 7, 3))
	actions.Gap = 1
	actions.Justify = JustifyEnd
	actions.SetSize(14, 3)
	header := New(DirRow, cell("›", 3, 3), cell("assistant", 14, 3), composed(actions))
	header.Gap = 1
	goldentest.RequireEqual(t, "message_header", borderedRender(header, 34, 3))
}

func TestBorderedChatWithCompletion(t *testing.T) {
	completion := New(DirColumn, label("$agent"), label("$model"), label("$env"))
	completion.SetSize(12, 9)
	page := New(DirColumn,
		cell("chat history", 38, 3),
		cell("draft a prompt", 38, 3),
		composed(completion),
		cell("session info", 38, 3),
	)
	goldentest.RequireEqual(t, "chat_completion", borderedRender(page, 38, 20))
}

func TestBorderedExplorer(t *testing.T) {
	content := New(DirColumn, cell("title", 28, 3), cell("content line 1\ncontent line 2", 28, 5))
	content.SetSize(28, 8)
	body := New(DirRow, cell("tree", 12, 8), composed(content))
	body.SetSize(40, 8)
	root := New(DirColumn, cell("header", 40, 3), composed(body), cell("status", 40, 3))
	goldentest.RequireEqual(t, "explorer", borderedRender(root, 40, 14))
}

func TestBorderedExplorerWithPreview(t *testing.T) {
	content := New(DirColumn,
		cell("docs/working/tui-sketch.md", 29, 3),
		cell("line one\nline two\nline three\nline four", 29, 8),
	)
	content.SetSize(29, 11)
	preview := New(DirColumn, cell("preview", 15, 3), cell("rendered", 15, 8))
	preview.SetSize(15, 11)
	body := New(DirRow, cell("tree\n- cmd\n- pkg\n- docs", 14, 11), composed(content), composed(preview))
	body.SetSize(58, 11)
	root := New(DirColumn,
		cell("veg ▸ explorer", 58, 3),
		composed(body),
		cell("esc back  ·  enter open", 58, 3),
	)
	root.Gap = 1
	goldentest.RequireEqual(t, "explorer_preview", borderedRender(root, 58, 20))
}

func TestBorderedHeaderDropdown(t *testing.T) {
	header := New(DirRow, cell("veg ▸ agent", 11, 3), cell("", 13, 3), cell("menu ▾", 10, 3))
	header.SetSize(34, 3)
	root := New(DirColumn, composed(header), cell("page content", 34, 9))
	root.SetSize(34, 12)
	dropdown := cell("settings\ntheme\nkeys", 12, 5).X(22).Y(3)
	Arrange(root, 34, 12)
	layers := append(layersOf(root.Children...), dropdown)
	goldentest.RequireEqual(t, "header_dropdown", bordered(lipgloss.NewCompositor(layers...).Render(), 36, 14))
}

func TestBorderedCommandDialogOverPage(t *testing.T) {
	root := New(DirColumn,
		cell("veg ▸ home", 40, 3),
		cell("home page", 40, 10),
		cell("q quit", 40, 3),
	)
	root.SetSize(40, 16)
	dialog := cell("commands\n❯ go to sessions\n  go to info\n  refresh status\nfilter: ses", 24, 9).X(8).Y(3).Z(1)
	Arrange(root, 40, 16)
	layers := append(layersOf(root.Children...), dialog)
	goldentest.RequireEqual(t, "command_dialog", bordered(lipgloss.NewCompositor(layers...).Render(), 42, 18))
}

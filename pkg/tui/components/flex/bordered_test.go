package flex

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
)

// Bordered renders are the readable ones: every leaf gets a box, so an empty
// region is visibly empty and a missing one is visibly absent. Flex itself
// knows nothing about borders — a leaf is a rect and its content, and the
// consumer draws the rect. That is exactly how a page uses flex: it receives a
// rectangle and styles it with lipgloss, the same styling the rest of the TUI
// uses.
//
// The composition path is the runtime's, not a bespoke one: one lipgloss layer
// per leaf at the rect flex computed, drawn by a compositor. A golden here
// therefore fails when geometry and rendering disagree, and the borders make
// the failure legible.
func borderedRender(root *Box, w, h int) string {
	l := Arrange(root, w, h)
	if l == nil {
		return ""
	}
	comp := lipgloss.NewCompositor(leafLayers(l)...)
	return comp.Render()
}

func leafLayers(l *Layout) []*lipgloss.Layer {
	if len(l.Box.Children) == 0 {
		if l.Rect.W <= 0 || l.Rect.H <= 0 {
			return nil
		}
		return []*lipgloss.Layer{
			lipgloss.NewLayer(bordered(l.Box.Content, l.Rect.W, l.Rect.H)).
				X(l.Rect.X).Y(l.Rect.Y),
		}
	}
	var out []*lipgloss.Layer
	for _, c := range l.Rects {
		out = append(out, leafLayers(c)...)
	}
	return out
}

// bordered draws content inside a rounded border occupying exactly w by h
// cells. Lipgloss Width/Height include the border in the block size (render
// subtracts the border before wrapping and adds it back), so the rect is passed
// straight through. A rect too small for a border renders as clipped plain
// content rather than growing past its rectangle.
func bordered(content string, w, h int) string {
	if w < 2 || h < 2 {
		return lipgloss.NewStyle().
			Width(max(0, w)).MaxWidth(max(0, w)).MaxHeight(max(0, h)).
			Render(content)
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		Width(w).Height(h).
		Render(content)
}

// The root frame: header, flexible page, status. This is the composition the
// runtime owns, so the golden is also a regression test for "does the middle
// fill the space the fixed rows leave".
func TestBorderedFrameFills(t *testing.T) {
	root := Column(
		Text("veg \u25b8 home").Fixed(0, 3),
		Text("page").WithFlex(1),
		Text("q quit").Fixed(0, 3),
	)
	goldentest.RequireEqual(t, "bordered/frame", borderedRender(root, 28, 13))
}

// The chat page: chat history flexes, activity and error appear only when set,
// the input is measured, session info has a fixed height. Each region is its
// own box so a collapsed chat history or a missing input is obvious.
func TestBorderedChatPage(t *testing.T) {
	chat := Column(
		Text("chat history").WithFlex(1),
		Text("activity").Fixed(0, 3),
		Text("input").Fixed(0, 4),
		Text("session info").Fixed(0, 3),
	)
	goldentest.RequireEqual(t, "bordered/chat", borderedRender(chat, 36, 16))
}

// The explorer page: a fixed tree column beside a flexible content column with
// a title row above the body. Nested containers get their own boxes at every
// level because every leaf is drawn into the rect it was given.
func TestBorderedExplorer(t *testing.T) {
	explorer := Column(
		Text("header").Fixed(0, 3),
		Row(
			Text("tree").Fixed(12, 0),
			Column(
				Text("title").Fixed(0, 3),
				Text("content line 1\ncontent line 2").WithFlex(1),
			).WithFlex(1),
		).WithFlex(1),
		Text("status").Fixed(0, 3),
	)
	goldentest.RequireEqual(t, "bordered/explorer", borderedRender(explorer, 40, 14))
}

// Proportional flex inside a bordered row: the boxes are where the cells went.
func TestBorderedFlexSharesAreVisible(t *testing.T) {
	root := Row(
		Text("one").WithFlex(1),
		Text("two").WithFlex(2),
		Text("three").WithFlex(1),
	)
	goldentest.RequireEqual(t, "bordered/flex_shares", borderedRender(root, 32, 5))
}

// A message header: a fixed rail, a flexible body, right-aligned actions.
func TestBorderedJustifyBetween(t *testing.T) {
	actions := Row(Text("copy"), Text("retry"))
	actions.Gap = 1
	actions.Justify = JustifyEnd

	header := Row(
		Text("\u203a").Fixed(3, 0),
		Text("assistant").WithFlex(1),
		actions,
	)
	header.Gap = 1
	goldentest.RequireEqual(t, "bordered/message_header", borderedRender(header, 34, 3))
}

// An empty leaf still draws its box while a zero-sized one draws nothing: the
// difference between empty and missing has to be visible in the render.
func TestBorderedEmptyIsNotMissing(t *testing.T) {
	root := Column(
		Text("").Fixed(0, 3),
		Text("body").WithFlex(1),
	)
	goldentest.RequireEqual(t, "bordered/empty_vs_missing", borderedRender(root, 20, 3))
}

// Align on the cross axis, with boxes to see it: stretch, center, and end all
// keep the child's box inside the container's rows.
func TestBorderedCrossAlign(t *testing.T) {
	stretch := Row(Text("a").Fixed(5, 3)).Fixed(0, 5)

	centered := Row(Text("mid").Fixed(5, 3)).Fixed(0, 5)
	centered.Align = AlignCenter

	ended := Row(Text("end").Fixed(5, 3)).Fixed(0, 5)
	ended.Align = AlignEnd

	root := Column(stretch, centered, ended)
	root.Gap = 1
	goldentest.RequireEqual(t, "bordered/cross_align", borderedRender(root, 22, 17))
}

// An area too small for the fixed rows: the flexible child clamps to zero and
// draws no box, while the fixed children keep their rows. Fixed children never
// shrink, so the frame overflows the area instead — the golden shows exactly
// two boxes, which is what "the body got nothing" looks like.
func TestBorderedOverflowClips(t *testing.T) {
	root := Column(
		Text("header").Fixed(0, 3),
		Text("body").WithFlex(1),
		Text("status").Fixed(0, 3),
	)
	golden := borderedRender(root, 18, 5)
	goldentest.RequireEqual(t, "bordered/overflow", golden)

	for i, line := range lineWidths(golden) {
		if line > 18 {
			t.Errorf("line %d width = %d, want at most 18", i, line)
		}
	}
	if n := strings.Count(golden, "body"); n != 0 {
		t.Errorf("body appears %d times, want 0: it had no rows to draw into", n)
	}
}

// The smallest useful frame: one flexed box in a tiny area still shows a
// border, so a page cannot silently render nothing at the edge of the size
// handled here.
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
			root := Column(Text("body").WithFlex(1))
			goldentest.RequireEqual(t, "bordered/small_"+tc.name, borderedRender(root, tc.w, tc.h))
		})
	}
}

// --- where this is headed ---

// A chat message is the composition the chat port proposal describes: a fixed
// rail, a flexible body with a metadata row over the content, and an action
// group pinned to the right. A full thread is a column of those, each message
// its own message component that arranges its own children.
func TestBorderedMessageThread(t *testing.T) {
	message := func(rail, who, meta, body string) *Box {
		actions := Row(
			Text("copy").Fixed(6, 3),
			Text("retry").Fixed(7, 3),
		)
		actions.Gap = 1
		actions.Justify = JustifyEnd

		metaRow := Row(
			Text(who).Fixed(9, 3),
			Text(meta).WithFlex(1),
			actions,
		)
		metaRow.Gap = 1

		return Row(
			Text(rail).Fixed(5, 0),
			Column(
				metaRow.Fixed(0, 3),
				Text(body).WithFlex(1),
			).WithFlex(1),
		)
	}

	thread := Column(
		message("\u203a", "user", "03:04", "add borders so the tests read").Fixed(0, 6),
		message("$", "agent", "03:04  \u00b7  $0.0042", "every leaf gets a box").Fixed(0, 6),
		Column(
			Text("tool fs_read").Fixed(0, 3),
			Text("pkg/tui/components/flex/box.go").WithFlex(1),
		).Fixed(0, 6),
		Text("input").Fixed(0, 3),
	)
	thread.Gap = 1
	goldentest.RequireEqual(t, "bordered/message_thread", borderedRender(thread, 60, 24))
}

// The chat input with command completion open: suggestions render as a list
// adjacent to the input, in the same column, so the input's height is measured
// and the chat history gives up the rows.
func TestBorderedChatWithCompletion(t *testing.T) {
	completion := Column(
		Text("$agent"),
		Text("$model"),
		Text("$env"),
	)
	page := Column(
		Text("chat history").WithFlex(1),
		Text("draft a prompt").Fixed(0, 3),
		completion.Fixed(12, 5),
		Text("session info").Fixed(0, 3),
	)
	goldentest.RequireEqual(t, "bordered/chat_completion", borderedRender(page, 38, 20))
}

// An explorer with a preview pane: fixed tree, flexible content, fixed preview,
// separated by a gap so the gap is visible as space between boxes.
func TestBorderedExplorerWithPreview(t *testing.T) {
	explorer := Column(
		Text("veg \u25b8 explorer").Fixed(0, 3),
		Row(
			Text("tree\n- cmd\n- pkg\n- docs").Fixed(14, 0),
			Column(
				Text("docs/working/tui-sketch.md").Fixed(0, 3),
				Text("line one\nline two\nline three\nline four").WithFlex(1),
			).WithFlex(2),
			Column(
				Text("preview").Fixed(0, 3),
				Text("rendered").WithFlex(1),
			).WithFlex(1),
		).WithFlex(1),
		Text("esc back  \u00b7  enter open").Fixed(0, 3),
	)
	explorer.Gap = 1
	goldentest.RequireEqual(t, "bordered/explorer_preview", borderedRender(explorer, 58, 20))
}

// A header with a dropdown open under it: the dropdown is a component that
// owns its own rect, drawn as a layer over the page at the header's bottom
// edge. Flex lays out the root; the compositor places the overlay.
func TestBorderedHeaderDropdown(t *testing.T) {
	root := Column(
		Row(Text("veg \u25b8 agent"), Text("").WithFlex(1), Text("menu \u25be")).Fixed(0, 3),
		Text("page content").WithFlex(1),
	)

	l := Arrange(root, 34, 12)
	layers := leafLayers(l)

	// The dropdown hangs off the header's bottom-right corner without
	// influencing the page layout: it is an overlay, not a flex child.
	headerRect := l.Rects[0].Rect
	dropdown := lipgloss.NewLayer(bordered("settings\ntheme\nkeys", 12, 5)).
		X(max(0, headerRect.X+headerRect.W-12)).
		Y(headerRect.Y + headerRect.H)
	layers = append(layers, dropdown)

	goldentest.RequireEqual(t, "bordered/header_dropdown",
		lipgloss.NewCompositor(layers...).Render())
}

// The command list dialog: a list of commands in a box centered over the page
// by the compositor, with the filter line as the first row.
func TestBorderedCommandDialogOverPage(t *testing.T) {
	root := Column(
		Text("veg \u25b8 home").Fixed(0, 3),
		Text("home page").WithFlex(1),
		Text("q quit").Fixed(0, 3),
	)
	l := Arrange(root, 40, 16)
	layers := leafLayers(l)

	dlgW, dlgH := 24, 9
	dialog := lipgloss.NewLayer(bordered("commands\n\u276f go to sessions\n  go to info\n  refresh status\nfilter: ses", dlgW, dlgH)).
		X((40 - dlgW) / 2).Y((16 - dlgH) / 2).Z(1)
	layers = append(layers, dialog)

	goldentest.RequireEqual(t, "bordered/command_dialog",
		lipgloss.NewCompositor(layers...).Render())
}

// Row gaps and justification with boxes: the space between children is the
// leftover cells, visible as blank columns between two bordered boxes.
func TestBorderedRowJustifyAndGap(t *testing.T) {
	for _, tc := range []struct {
		name string
		j    Justify
		gap  int
	}{
		{"start", JustifyStart, 0},
		{"between", JustifyBetween, 0},
		{"center", JustifyCenter, 0},
		{"end", JustifyEnd, 0},
		{"gap2", JustifyStart, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := Row(Text("left").Fixed(8, 3), Text("right").Fixed(7, 3))
			root.Justify = tc.j
			root.Gap = tc.gap
			goldentest.RequireEqual(t, "bordered/row_"+tc.name, borderedRender(root, 30, 3))
		})
	}
}

// A row that cannot fit its fixed children: the boxes run past the area's
// right edge and are clipped by the compositor, never wrapped.
func TestBorderedRowOverflow(t *testing.T) {
	root := Row(
		Text("tree").Fixed(14, 3),
		Text("content").Fixed(20, 3),
	)
	golden := borderedRender(root, 24, 3)
	goldentest.RequireEqual(t, "bordered/row_overflow", golden)

	for i, line := range lineWidths(golden) {
		if line > 24 {
			t.Errorf("line %d width = %d, want at most 24", i, line)
		}
	}
}

// Auto-sized children next to bordered ones: content measurement decides a box's
// main-axis size, so a label column fits its widest line with no width set.
func TestBorderedAutoSizedLabels(t *testing.T) {
	root := Column(
		Row(Text("agent").Fixed(9, 3), Text("planner").WithFlex(1)).Fixed(0, 3),
		Row(Text("model name").Fixed(13, 3), Text("glm-5.3").WithFlex(1)).Fixed(0, 3),
		Row(Text("env").Fixed(9, 3), Text("debian13").WithFlex(1)).Fixed(0, 3),
	)
	goldentest.RequireEqual(t, "bordered/labels", borderedRender(root, 34, 9))
}

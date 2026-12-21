package runtime

import (
	"image"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/components/flex"
	"github.com/verdverm/veg/pkg/tui/components/topbar"
	"github.com/verdverm/veg/pkg/tui/core"
)

// topbar is the one-row header the runtime places above the active page.
//
// rootColumn builds the root flex column: the topbar is a fixed-height first
// child and the page's layers are the flex child that takes the rest of the
// window. flex measures the topbar's rendered height, so nothing here counts
// rows.
func (r *Runtime) rootColumn(pageLayers []*lipgloss.Layer) []*lipgloss.Layer {
	r.topbar.SetWidth(r.width)
	r.topbar.SetPath(r.path)

	pageBox := flex.New(flex.DirColumn)
	for _, l := range pageLayers {
		pageBox.Children = append(pageBox.Children, l)
	}
	pageBox.Flex = 1

	root := flex.New(flex.DirColumn, r.topbar.Layer(), pageBox)
	root.SetSize(r.width, r.height)
	flex.Arrange(root, r.width, r.height)
	return root.Layers()
}

// topbarOffset is the rendered height the topbar takes above the page's layers.
func (r *Runtime) topbarOffset() int {
	if r.width <= 0 {
		return 0
	}
	return lipgloss.Height(r.topbar.View())
}

// topbarModel is the runtime's topbar component.
func newTopbar(t core.Theme, path string) *topbar.Model { return topbar.New(t, path) }

// forward sends a message to the active page and returns its command.
func (r *Runtime) forward(msg tea.Msg) tea.Cmd {
	p := r.ActivePage()
	if p == nil {
		return nil
	}
	_, cmd := p.Update(msg)
	return cmd
}

// forwardSize sends the window size to the active page. The page owns the
// whole window; composition is the page's business, not the runtime's.
func (r *Runtime) forwardSize() tea.Cmd {
	if r.width <= 0 || r.height <= 0 || r.ActivePage() == nil {
		return nil
	}
	return r.forward(tea.WindowSizeMsg{Width: r.width, Height: r.height})
}

// View renders the active page's layers and the dialog overlay. It arranges
// nothing, measures nothing, and names no region of its own.
func (r *Runtime) View() tea.View {
	pageLayers, pageOffsets := r.pageLayers()

	layers := r.rootColumn(pageLayers)
	root := lipgloss.NewLayer("", layers...)
	offsets := core.NewOffsets()
	for id, p := range pageOffsets {
		offsets.Set(id, image.Point{X: p.X, Y: p.Y + r.topbarOffset()})
	}

	overlay := r.dialogs.Layer(r.width, r.height)

	view := tea.NewView("")
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	view.WindowTitle = "veg"

	comp := lipgloss.NewCompositor(root)

	// Consume-all parity: while a dialog is open every page layer loses its ID,
	// so Compositor.Hit can only return the overlay. Empty-ID layers are
	// invisible to Hit.
	if overlay != nil {
		masked := make([]*lipgloss.Layer, len(pageLayers))
		for i, layer := range pageLayers {
			copy := *layer
			masked[i] = copy.ID("")
		}
		root = lipgloss.NewLayer("", masked...)
		root.AddLayers(overlay)
		comp = lipgloss.NewCompositor(root)
	}

	view.SetContent(comp.Render())
	view.OnMouse = r.mouseHandler(comp)

	// An open dialog owns the cursor; otherwise the page's declaration wins.
	if cursor := r.dialogs.Cursor(overlay); cursor != nil {
		view.Cursor = cursor
	} else if cursor := r.pageCursor(offsets); cursor != nil {
		view.Cursor = cursor
	}

	return view
}

// pageLayers returns the active page's layers plus their absolute offsets. A
// plain string page is wrapped in one layer so the runtime still has a hittable
// region for it. LayerContributor is the only source of geometry here: the page
// hands up layers, this View is the one place they become a string.
func (r *Runtime) pageLayers() ([]*lipgloss.Layer, map[string]image.Point) {
	page := r.ActivePage()
	if page == nil {
		layer := lipgloss.NewLayer("").ID(pageLayerID("none"))
		return []*lipgloss.Layer{layer}, map[string]image.Point{pageLayerID("none"): {}}
	}
	if lc, ok := page.(core.LayerContributor); ok {
		if layers := lc.Layers(); len(layers) > 0 {
			return layers, core.LayerOffsets(layers...)
		}
	}

	content := page.View().Content
	id := pageLayerID(page.Route())
	layer := lipgloss.NewLayer(content).ID(id)
	return []*lipgloss.Layer{layer}, map[string]image.Point{id: {}}
}

func pageLayerID(route string) string { return "page." + route }

// pageCursor resolves the page-declared cursor: the page reports a position
// relative to one of its own layers, and the runtime adds that layer's recorded
// absolute position.
func (r *Runtime) pageCursor(offsets *core.Offsets) *tea.Cursor {
	provider, ok := r.ActivePage().(core.CursorProvider)
	if !ok {
		return nil
	}
	layerID, cursor := provider.Cursor()
	if cursor == nil || layerID == "" {
		return nil
	}
	pos, ok := offsets.Get(layerID)
	if !ok {
		return nil
	}
	// Copy: View must not mutate page state, and accumulating the offset into
	// the page's own cursor would walk it off-screen one frame at a time.
	frame := *cursor
	frame.X += pos.X
	frame.Y += pos.Y
	return &frame
}

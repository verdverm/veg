package runtime

import (
	"image"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/components/flex"
	"github.com/verdverm/veg/pkg/tui/core"
)

// topbar is the one-row header the runtime places above the active page.
//
// rootColumn builds the root flex column: the topbar is the measured first
// child and the page's own layer tree hangs under one opaque parent, so the
// page's arranged X/Y survive. flex only positions the group below the bar;
// it measures the bar's rendered height, so nothing here counts rows.
// It returns the arranged layers and the Y where the page group was placed,
// read from the parent the runtime itself created — not from an index into
// the root's children.
func (r *Runtime) rootColumn(pageLayers []*lipgloss.Layer) ([]*lipgloss.Layer, int) {
	r.topbar.SetWidth(r.width)
	r.topbar.SetPath(r.path)

	pageParent := lipgloss.NewLayer("", pageLayers...)
	root := flex.New(flex.DirColumn, r.topbar.Layer(), pageParent)
	root.SetSize(r.width, r.height)
	flex.Arrange(root, r.width, r.height)
	return root.Layers(), pageParent.GetY()
}

// forward sends a message to the active page and returns its command.
func (r *Runtime) forward(msg tea.Msg) tea.Cmd {
	p := r.ActivePage()
	if p == nil {
		return nil
	}
	_, cmd := p.Update(msg)
	return cmd
}

// View renders the active page's layers and the dialog overlay. It arranges
// no page geometry of its own: the page's flex decided its layers' positions,
// and rootColumn's arrange placed the group below the topbar.
func (r *Runtime) View() tea.View {
	pageLayers, pageOffsets := r.pageLayers()
	overlay := r.dialogs.Layer(r.width, r.height)

	// Consume-all parity: while a dialog is open every page layer loses its ID,
	// so Compositor.Hit can only return the overlay. Empty-ID layers are
	// invisible to Hit. The masking happens before the frame is arranged so the
	// topbar is still part of the root column — the dialog path is the same path,
	// not a separate one that drops the chrome.
	if overlay != nil {
		masked := make([]*lipgloss.Layer, len(pageLayers))
		for i, layer := range pageLayers {
			copy := *layer
			masked[i] = copy.ID("")
		}
		pageLayers = masked
	}

	layers, pageTop := r.rootColumn(pageLayers)
	if overlay != nil {
		// The topbar loses its ID too: with a modal up, Hit must only ever
		// return the overlay.
		for i, l := range layers {
			copy := *l
			layers[i] = copy.ID("")
		}
	}
	root := lipgloss.NewLayer("", layers...)
	offsets := core.NewOffsets()
	for id, p := range pageOffsets {
		offsets.Set(id, image.Point{X: p.X, Y: p.Y + pageTop})
	}

	view := tea.NewView("")
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	view.WindowTitle = "veg"

	if overlay != nil {
		root.AddLayers(overlay)
	}
	comp := lipgloss.NewCompositor(root)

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

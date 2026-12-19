package runtime

import (
	"image"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/components/chrome"
	"github.com/verdverm/veg/pkg/tui/core"
)

// forward sends a message to the active page and returns its command.
func (r *Runtime) forward(msg tea.Msg) tea.Cmd {
	p := r.ActivePage()
	if p == nil {
		return nil
	}
	_, cmd := p.Update(msg)
	return cmd
}

// chromeHeight is the measured height of the header and status bars. It derives
// from the same rendered chrome View assembles, so layout and frame cannot
// drift apart.
func (r *Runtime) chromeHeight() int {
	header := chrome.Header(r.theme, r.width, "veg", r.ActivePath(), r.activeTitle())
	status := chrome.StatusBar(r.theme, r.width, r.statusStrings(), r.globals.ShortHelp())
	return lipgloss.Height(header) + lipgloss.Height(status)
}

// pageArea is the region a page may draw into: full width, window height minus
// measured chrome. ok is false before the first WindowSizeMsg.
func (r *Runtime) pageArea() (w, h int, ok bool) {
	if r.width <= 0 || r.height <= 0 {
		return 0, 0, false
	}
	return r.width, max(1, r.height-r.chromeHeight()), true
}

// forwardSize sends the page area, not the window, to the active page.
func (r *Runtime) forwardSize() tea.Cmd {
	w, h, ok := r.pageArea()
	if !ok || r.ActivePage() == nil {
		return nil
	}
	return r.forward(tea.WindowSizeMsg{Width: w, Height: h})
}

// View assembles the frame: header, page, status, and the dialog overlay.
func (r *Runtime) View() tea.View {
	header := chrome.Header(r.theme, r.width, "veg", r.ActivePath(), r.activeTitle())
	status := chrome.StatusBar(r.theme, r.width, r.statusStrings(), r.globals.ShortHelp())

	headerH := lipgloss.Height(header)
	statusH := lipgloss.Height(status)
	pageAreaH := max(0, r.height-headerH-statusH)

	headerLayer := lipgloss.NewLayer(header).ID(core.LayerHeader)
	statusLayer := lipgloss.NewLayer(status).ID(core.LayerStatus)
	statusLayer.Y(max(0, r.height-statusH))

	// Page layers are stacked by measured height inside the page area, and the
	// resulting offsets are recorded here: lipgloss exposes no child list and
	// GetX/GetY are parent-relative, so absolute positions have to be computed
	// while the frame is assembled rather than read back later.
	pageLayers, pageOffsets := r.pageLayers(pageAreaH)

	container := lipgloss.NewLayer("", pageLayers...).Y(headerH)

	offsets := core.NewOffsets()
	offsets.Set(core.LayerHeader, image.Point{})
	offsets.Set(core.LayerStatus, image.Point{Y: max(0, r.height-statusH)})
	offsets.SetAll(pageOffsets, image.Point{Y: headerH})

	root := lipgloss.NewLayer("")
	root.AddLayers(headerLayer, statusLayer, container)

	// Read-only: the manager was sized in Update, so Layer only measures the
	// dialog's current content and centers it.
	overlay := r.dialogs.Layer(r.width, r.height)

	view := tea.NewView("")
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	view.WindowTitle = "veg"

	comp := lipgloss.NewCompositor(root)

	// Consume-all parity: while a dialog is open every non-overlay layer loses
	// its ID, so Compositor.Hit can only return the overlay. Empty-ID layers are
	// invisible to Hit.
	if overlay != nil {
		headerLayer.ID("")
		statusLayer.ID("")
		for _, l := range pageLayers {
			l.ID("")
		}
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

// pageLayers returns the active page's layers plus their offsets within the
// page area. A plain string page is wrapped in one full-area layer so the
// runtime still has a hittable region for it.
func (r *Runtime) pageLayers(areaHeight int) ([]*lipgloss.Layer, map[string]image.Point) {
	page := r.ActivePage()
	if page == nil {
		layer := lipgloss.NewLayer("").ID(pageLayerID("none"))
		return []*lipgloss.Layer{layer}, map[string]image.Point{pageLayerID("none"): {}}
	}
	if lc, ok := page.(core.LayerContributor); ok {
		if layers := lc.Layers(); len(layers) > 0 {
			return layers, core.StackLayers(layers...)
		}
	}

	content := page.View().Content
	if r.width > 0 {
		content = lipgloss.NewStyle().
			Width(r.width).
			Height(max(0, areaHeight)).
			MaxWidth(r.width).
			MaxHeight(max(0, areaHeight)).
			Render(content)
	}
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

func (r *Runtime) activeTitle() string {
	p := r.ActivePage()
	if p == nil {
		return ""
	}
	return p.Title()
}

func (r *Runtime) statusStrings() []string {
	out := make([]string, 0, len(r.status))
	for _, item := range r.status {
		if item.Render == nil {
			continue
		}
		if s := item.Render(r.theme); s != "" {
			out = append(out, s)
		}
	}
	if r.msg != "" {
		out = append(out, r.theme.Text().Render(r.msg))
	}
	if r.err != nil {
		out = append(out, r.theme.StatusErr().Render(r.err.Error()))
	}
	return out
}

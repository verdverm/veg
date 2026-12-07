package core

import (
	"testing"

	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// mousePage implements Page + mouseHandler + cursorProvider for tests.
type mousePage struct {
	stubPage
	hits        []string
	relX, relY  int
	cursorLayer string
}

func (m *mousePage) Update(msg tea.Msg) (tea.Model, tea.Cmd) { return m, nil }

func (m *mousePage) HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd {
	m.hits = append(m.hits, id)
	m.relX, m.relY = relX, relY
	return nil
}

func (m *mousePage) Cursor() (string, *tea.Cursor) {
	if m.cursorLayer == "" {
		return "", nil
	}
	return m.cursorLayer, &tea.Cursor{X: 2, Y: 1}
}

func newMouseShell(t *testing.T) (*Shell, *mousePage) {
	t.Helper()
	page := &mousePage{stubPage: stubPage{route: "stub"}}
	m := mockModule{}
	s, err := NewShell(NewTheme(true), []Module{m}, "stub/x")
	if err != nil {
		t.Fatal(err)
	}
	// replace the factory-built page with our instrumented one
	s.pages["stub/x"] = page
	s.active = page
	_, _ = s.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return s, page
}

func TestOnMouseHitCoordinates(t *testing.T) {
	s, page := newMouseShell(t)
	v := s.View()
	if v.OnMouse == nil {
		t.Fatal("View.OnMouse not set")
	}

	// Click at header line 0 hits chrome.header, not the page.
	click := mouseClickMsg(10, 0)
	cmd := v.OnMouse(click)
	msg := cmd()
	hit, ok := msg.(LayerHitMsg)
	if !ok {
		t.Fatalf("expected LayerHitMsg, got %T", msg)
	}
	if hit.ID != "chrome.header" {
		t.Errorf("hit ID = %q, want chrome.header", hit.ID)
	}

	// Click inside the page area: page layer starts at Y(headerH). Click at
	// row 0 of the page layer itself (first line of page content).
	headerH := lipglossHeight(s)
	y := headerH
	msg = v.OnMouse(mouseClickMsg(7, y))()
	hit, ok = msg.(LayerHitMsg)
	if !ok {
		t.Fatalf("expected LayerHitMsg, got %T", msg)
	}
	if hit.ID != "page.stub/x.main" {
		t.Errorf("hit ID = %q, want page.stub/x.main", hit.ID)
	}
	if hit.RelX != 7 || hit.RelY != 0 {
		t.Errorf("RelX/RelY = %d/%d, want 7/0", hit.RelX, hit.RelY)
	}

	// Delivering to the shell routes to the page handler.
	_, _ = s.Update(hit)
	if len(page.hits) != 1 || page.hits[0] != "page.stub/x.main" {
		t.Errorf("page hits = %v", page.hits)
	}
	if page.relX != 7 || page.relY != 0 {
		t.Errorf("page rel = %d/%d, want 7/0", page.relX, page.relY)
	}
}

func TestOnMouseNoHit(t *testing.T) {
	s, _ := newMouseShell(t)
	v := s.View()
	// A click outside any layer content (root has empty content and its own
	// bounds still cover the canvas; use chrome line but beyond width).
	msg := v.OnMouse(mouseClickMsg(200, 200))()
	if msg != nil {
		t.Errorf("expected nil msg for out-of-bounds click, got %v", msg)
	}
}

func TestCursorResolution(t *testing.T) {
	s, page := newMouseShell(t)
	page.cursorLayer = "page.stub/x.main"
	v := s.View()
	if v.Cursor == nil {
		t.Fatal("expected cursor, got nil")
	}
	headerH := lipglossHeight(s)
	// Page declared (2,1) within its layer; layer starts at Y(headerH).
	if v.Cursor.X != 2 {
		t.Errorf("cursor X = %d, want 2", v.Cursor.X)
	}
	if v.Cursor.Y != headerH+1 {
		t.Errorf("cursor Y = %d, want %d", v.Cursor.Y, headerH+1)
	}

	// Unknown layer ID -> no cursor.
	page.cursorLayer = "page.nope"
	v = s.View()
	if v.Cursor != nil {
		t.Errorf("expected nil cursor for unknown layer, got %v", v.Cursor)
	}
}

func TestNotFoundPage(t *testing.T) {
	s, err := NewShell(NewTheme(true), []Module{mockModule{}}, "no/such/path")
	if err != nil {
		t.Fatal(err)
	}
	if s.Path() != "no/such/path" {
		t.Errorf("path = %q", s.Path())
	}
	if s.ActivePage().Route() != "not-found" {
		t.Errorf("route = %q", s.ActivePage().Route())
	}
	// esc walks history back from not-found (initial entry -> home)
	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if s.Path() != "home" {
		t.Errorf("esc from not-found: path = %q", s.Path())
	}
}

func lipglossHeight(s *Shell) int {
	return lipgloss.Height(s.renderHeader(s.width))
}

// helpers keeping the test file free of imports it does not need elsewhere.
func mouseClickMsg(x, y int) tea.MouseMsg {
	return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
}

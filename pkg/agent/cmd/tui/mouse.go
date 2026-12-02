package tui

import (
	tea "charm.land/bubbletea/v2"
)

// Mouse hit-testing infrastructure.
//
// Bubble Tea v2 delivers all mouse events to the root model with absolute
// screen coordinates; there is no framework-level routing by position
// (tea.View.OnMouse is a manual hook, not a dispatcher). This file provides
// the app-level equivalent:
//
//   - the active view registers ONE hitbox covering its content area while
//     it renders; all position logic lives inside the view itself
//   - the root model hit-tests incoming mouse events against that hitbox
//   - the hitbox is rebuilt every View cycle from live component sizes, so
//     it always matches the frame the user is looking at, including after
//     resizes
//
// Mouse events reference the last rendered frame, and the hitbox is captured
// during that same render, so it cannot go stale: a WindowSizeMsg triggers
// re-layout and a fresh View before any new mouse event is processed.

// mouseZone is the hitbox for a view's content area. Coordinates are
// absolute screen cells (0-based, row 0 is the header). The handlers receive
// the event position and decide what it means for their own layout.
type mouseZone struct {
	x, y, w, h int

	// onClick is invoked for MouseClickMsg inside the region.
	onClick func(x, y int)

	// onWheel is invoked for MouseWheelMsg inside the region. It receives
	// the wheel direction and returns any resulting command.
	onWheel func(down bool, x, y int) tea.Cmd
}

// mouseZoneProvider is implemented by views that declare a mouse hitbox.
type mouseZoneProvider interface {
	mouseZone() mouseZone
}

// inZone reports whether the cell (x, y) is inside the zone.
func inZone(z mouseZone, x, y int) bool {
	return x >= z.x && x < z.x+z.w && y >= z.y && y < z.y+z.h
}

// updateMouse routes a mouse message against the active view's hitbox.
// Returns true when the message was consumed.
func (m *Model) updateMouse(msg tea.Msg) (bool, tea.Cmd) {
	if m.zones == nil {
		return false, nil
	}
	zone := *m.zones

	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		if m.dialogs.active != nil {
			// dialogs cover the screen center; do not hit the base view
			return true, nil
		}
		if inZone(zone, msg.X, msg.Y) && zone.onClick != nil {
			zone.onClick(msg.X, msg.Y)
		}
		return true, nil

	case tea.MouseWheelMsg:
		if m.dialogs.active != nil {
			return true, nil
		}
		mouse := msg.Mouse()
		if inZone(zone, mouse.X, mouse.Y) && zone.onWheel != nil {
			return true, zone.onWheel(mouse.Button == tea.MouseWheelDown, mouse.X, mouse.Y)
		}
		return true, nil

	case tea.MouseMotionMsg, tea.MouseReleaseMsg:
		// no behavior; consume so views never double-handle mouse
		return true, nil
	}
	return false, nil
}

package agent

import (
	"context"
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/verdverm/veg/pkg/tui/core"
)

func TestSessionsPageSelectionAndNav(t *testing.T) {
	page := NewSessionsPage(core.NewTheme(true), core.MockSessions{})
	_, _ = page.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	// down moves selection
	_, _ = page.Update(tea.KeyPressMsg{Code: 'j'})
	content := ansi.Strip(page.View().Content)
	if !strings.Contains(content, "Debug Dagger pipeline") {
		t.Errorf("second session missing:\n%s", content)
	}

	// enter emits NavigateMsg to the selected session chat
	_, cmd := page.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter did not produce a command")
	}
	msg := cmd()
	nav, ok := msg.(core.NavigateMsg)
	if !ok {
		t.Fatalf("expected NavigateMsg, got %T", msg)
	}
	if nav.Path != "agent/sessions/mock-2/chat" {
		t.Errorf("nav path = %q", nav.Path)
	}
}

func TestChatPageDraft(t *testing.T) {
	sums, _ := core.MockSessions{}.List(context.Background())
	snap, _ := core.MockSessions{}.Get(context.Background(), sums[0].ID)
	page := NewChatPage(core.NewTheme(true), snap.Summary, snap.History)

	for _, r := range "hi" {
		_, _ = page.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	content := ansi.Strip(page.View().Content)
	if !strings.Contains(content, "input (not submitted): hi") {
		t.Errorf("draft not shown:\n%s", content)
	}
	// non-submitting: history unchanged
	if strings.Count(content, "user:") != len(snap.History)/2+0 && !strings.Contains(content, "user:") {
		t.Error("history lost")
	}
}

func TestInfoPageTabs(t *testing.T) {
	page := NewInfoPage(core.NewTheme(true), "mock-1")
	_, _ = page.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	content := ansi.Strip(page.View().Content)
	if !strings.Contains(content, "[history]") {
		t.Errorf("tab 2 not selected:\n%s", content)
	}
}

package core

import (
	"testing"

	"charm.land/bubbletea/v2"
)

func TestRoutePatternMatch(t *testing.T) {
	tests := []struct {
		pattern string
		path    string
		want    map[string]string
	}{
		{"home", "home", map[string]string{}},
		{"home", "/home", map[string]string{}},
		{"home", "other", nil},
		{"agent/sessions", "agent/sessions", map[string]string{}},
		{"agent/sessions", "agent", nil},
		{"agent/sessions/:sid/chat", "agent/sessions/mock-1/chat", map[string]string{"sid": "mock-1"}},
		{"agent/sessions/:sid/chat", "agent/sessions/mock-1/info", nil},
		{"agent/sessions/:sid/chat", "agent/sessions/chat", nil},
	}
	for _, tt := range tests {
		rp, err := parseRoutePattern(tt.pattern)
		if err != nil {
			t.Fatalf("parse %q: %v", tt.pattern, err)
		}
		got, ok := rp.match(tt.path)
		if len(got) != len(tt.want) || ok != (tt.want != nil) {
			t.Errorf("%q vs %q: got %v, want %v", tt.pattern, tt.path, got, tt.want)
			continue
		}
		if !ok && tt.want != nil {
			t.Errorf("%q vs %q: no match, want %v", tt.pattern, tt.path, tt.want)
			continue
		}
		for k, v := range tt.want {
			if got[k] != v {
				t.Errorf("%q vs %q: param %q = %q, want %q", tt.pattern, tt.path, k, got[k], v)
			}
		}
	}
}

func TestParseRoutePatternErrors(t *testing.T) {
	for _, bad := range []string{"", "/", "a//b", "a/:/b"} {
		if _, err := parseRoutePattern(bad); err == nil {
			t.Errorf("parseRoutePattern(%q): expected error", bad)
		}
	}
}

func TestRouterResolve(t *testing.T) {
	r := NewRouter()
	if err := r.Register("home", func(p map[string]string) Page { return &stubPage{route: "home"} }); err != nil {
		t.Fatal(err)
	}
	if err := r.Register("agent/sessions/:sid/chat", func(p map[string]string) Page {
		return &stubPage{route: "agent.sessions.chat", params: p}
	}); err != nil {
		t.Fatal(err)
	}

	page, params, err := r.Resolve("agent/sessions/mock-1/chat")
	if err != nil {
		t.Fatal(err)
	}
	if page.Route() != "agent.sessions.chat" || params["sid"] != "mock-1" {
		t.Errorf("got %q %v", page.Route(), params)
	}

	// unknown path -> not-found page when installed
	r.SetNotFound(func(p map[string]string) Page { return &stubPage{route: "not-found"} })
	page, _, err = r.Resolve("no/such/path")
	if err != nil || page.Route() != "not-found" {
		t.Errorf("not-found: page=%v err=%v", page, err)
	}

	// empty path defaults to home
	page, _, err = r.Resolve("")
	if err != nil || page.Route() != "home" {
		t.Errorf("empty path: page=%v err=%v", page, err)
	}
}

type stubPage struct {
	route  string
	params map[string]string
}

func (s *stubPage) Init() tea.Cmd { return nil }
func (s *stubPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok && key.String() == "x" {
		return s, func() tea.Msg { return nil }
	}
	return s, nil
}
func (s *stubPage) Route() string  { return s.route }
func (s *stubPage) Title() string  { return s.route }
func (s *stubPage) View() tea.View { return tea.NewView("stub page content") }

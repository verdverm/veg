package core

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

type testPage struct{ route string }

func (p *testPage) Init() tea.Cmd                       { return nil }
func (p *testPage) Update(tea.Msg) (tea.Model, tea.Cmd) { return p, nil }
func (p *testPage) View() tea.View                      { return tea.NewView(p.route) }
func (p *testPage) Route() string                       { return p.route }
func (p *testPage) Title() string                       { return p.route }

func testRouter(t *testing.T) *Router {
	t.Helper()
	table := NewRouteTable()
	for _, pattern := range []string{"home", "a/:x"} {
		route := pattern
		if err := table.Add(pattern, func(PageCtx, map[string]string) Page {
			return &testPage{route: route}
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := table.Add(NotFound, NotFoundPage()); err != nil {
		t.Fatal(err)
	}
	return NewRouter(table, PageCtx{Theme: DefaultTheme()})
}

func TestRouterNavigateHistory(t *testing.T) {
	tests := []struct {
		name     string
		navigate func(r *Router) error
		want     string
	}{
		{
			// The first navigation is the one that used to panic: history is
			// empty while the cursor already sits at 0.
			name: "first navigation",
			navigate: func(r *Router) error {
				_, err := r.Navigate("home", nil)
				return err
			},
			want: "home",
		},
		{
			// Navigating to the current path must not grow history.
			name: "repeat current",
			navigate: func(r *Router) error {
				if _, err := r.Navigate("home", nil); err != nil {
					return err
				}
				_, err := r.Navigate("home", nil)
				return err
			},
			want: "home",
		},
		{
			name: "branch truncates forward",
			navigate: func(r *Router) error {
				for _, p := range []string{"home", "a/1", "a/2"} {
					if _, err := r.Navigate(p, nil); err != nil {
						return err
					}
				}
				// back to a/1, then branch: a/2 must be dropped
				if _, ok := r.Back(); !ok {
					t.Fatal("back failed")
				}
				_, err := r.Navigate("home", nil)
				return err
			},
			want: "home",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := testRouter(t)
			if err := tc.navigate(r); err != nil {
				t.Fatalf("navigate: %v", err)
			}
			if got := r.CurrentPath(); got != tc.want {
				t.Errorf("CurrentPath = %q, want %q", got, tc.want)
			}
			if r.cursor != len(r.paths)-1 {
				t.Errorf("cursor %d != len(paths)-1 %d (history: %v)", r.cursor, len(r.paths)-1, r.paths)
			}
		})
	}
}

func TestRouterBackForward(t *testing.T) {
	r := testRouter(t)
	for _, p := range []string{"home", "a/1", "a/2"} {
		if _, err := r.Navigate(p, nil); err != nil {
			t.Fatal(err)
		}
	}

	// Back walks history to the start, and no further.
	for range 4 {
		r.Back()
	}
	if got := r.CurrentPath(); got != "home" {
		t.Fatalf("after Back: CurrentPath = %q, want home", got)
	}

	// Forward walks to the end, and no further.
	for range 4 {
		r.Forward()
	}
	if got := r.CurrentPath(); got != "a/2" {
		t.Fatalf("after Forward: CurrentPath = %q, want a/2", got)
	}
}

func TestRouterNavigateOrNotFound(t *testing.T) {
	r := testRouter(t)

	// An unresolvable path becomes a page, and is still navigable.
	page, err := r.NavigateOrNotFound("no/such/route", nil)
	if err != nil {
		t.Fatalf("NavigateOrNotFound: %v", err)
	}
	if page.Route() != NotFound {
		t.Errorf("route = %q, want %q", page.Route(), NotFound)
	}
	if got := r.CurrentPath(); got != "notfound/no~such~route" {
		t.Errorf("CurrentPath = %q", got)
	}

	// An empty path has nothing to encode, so it is an error, not a page.
	if _, err := r.NavigateOrNotFound("", nil); err == nil {
		t.Error("empty path: expected an error")
	}
}

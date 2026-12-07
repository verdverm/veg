package core

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Route is a resolved path: the pattern that matched plus the params pulled out
// of it. Params are always present for every `:name` segment in Pattern.
type Route struct {
	Pattern string
	Params  map[string]string
}

// Path renders the route back to a path string, substituting params for their
// names.
func (r Route) Path() string {
	segs := SplitPath(r.Pattern)
	for i, s := range segs {
		if IsParam(s) {
			segs[i] = r.Params[ParamName(s)]
		}
	}
	return strings.Join(segs, "/")
}

// NavigateMsg asks the shell to show the given path. Pages emit it; they never
// reach into shell state to change the view.
type NavigateMsg struct {
	Path   string
	Params map[string]string
}

// GoTo wraps a NavigateMsg in a command so a page or dialog can navigate by
// returning a Cmd from Update.
func GoTo(path string, params map[string]string) tea.Cmd {
	return func() tea.Msg { return NavigateMsg{Path: path, Params: params} }
}

// BackMsg and ForwardMsg walk the router history.
type BackMsg struct{}
type ForwardMsg struct{}

// RouteTable maps path patterns to page factories. A pattern is
// slash-separated segments where a segment starting with `:` is a param:
//
//	home
//	agent/sessions
//	agent/sessions/:sid/chat
//
// The table is the registry: there is no route switch anywhere else.
type RouteTable struct {
	entries []routeEntry
}

type routeEntry struct {
	pattern string
	segs    []string
	factory PageFactory
}

func NewRouteTable() *RouteTable {
	return &RouteTable{}
}

// ErrNoRoute is returned by Resolve for paths that match no pattern.
var ErrNoRoute = fmt.Errorf("no route matches")

// Add registers a page factory under a pattern. Registering the same pattern
// twice, or a malformed pattern, is an error.
func (rt *RouteTable) Add(pattern string, factory PageFactory) error {
	segs, err := ValidPattern(pattern)
	if err != nil {
		return err
	}
	if factory == nil {
		return fmt.Errorf("route %q has no factory", pattern)
	}
	normal := strings.Join(segs, "/")
	for _, e := range rt.entries {
		if e.pattern == normal {
			return fmt.Errorf("route %q already registered", normal)
		}
	}
	rt.entries = append(rt.entries, routeEntry{pattern: normal, segs: segs, factory: factory})
	return nil
}

// Patterns lists registered patterns, sorted, for help and palette content.
func (rt *RouteTable) Patterns() []string {
	out := make([]string, 0, len(rt.entries))
	for _, e := range rt.entries {
		out = append(out, e.pattern)
	}
	sort.Strings(out)
	return out
}

// Resolve matches a path ("agent/sessions/mock-1/chat") against the table.
func (rt *RouteTable) Resolve(path string) (Route, error) {
	segs, err := ValidPath(path)
	if err != nil {
		return Route{}, err
	}
	for _, e := range rt.entries {
		if len(e.segs) != len(segs) {
			continue
		}
		params := make(map[string]string, len(segs))
		ok := true
		for i, es := range e.segs {
			if IsParam(es) {
				if segs[i] == "" {
					ok = false
					break
				}
				params[ParamName(es)] = segs[i]
				continue
			}
			if es != segs[i] {
				ok = false
				break
			}
		}
		if ok {
			return Route{Pattern: e.pattern, Params: params}, nil
		}
	}
	return Route{}, fmt.Errorf("%w: %q", ErrNoRoute, path)
}

// PageKey identifies a page instance: the pattern plus the concrete params, in
// pattern order. Two sessions matching the same pattern get distinct keys, so
// draft UI state cannot leak between them.
func (rt *RouteTable) PageKey(route Route) string {
	var sb strings.Builder
	sb.WriteString(route.Pattern)
	for _, seg := range SplitPath(route.Pattern) {
		if !IsParam(seg) {
			continue
		}
		sb.WriteString("/")
		sb.WriteString(route.Params[ParamName(seg)])
	}
	return sb.String()
}

// Factory returns the factory registered for a pattern.
func (rt *RouteTable) Factory(pattern string) PageFactory {
	for _, e := range rt.entries {
		if e.pattern == pattern {
			return e.factory
		}
	}
	return nil
}

func SplitPath(p string) []string {
	return strings.Split(strings.Trim(p, "/"), "/")
}

func IsParam(seg string) bool     { return strings.HasPrefix(seg, ":") }
func ParamName(seg string) string { return seg[1:] }

// ValidPattern normalizes and validates a route pattern.
func ValidPattern(p string) ([]string, error) {
	segs := SplitPath(p)
	if len(segs) == 0 || segs[0] == "" {
		return nil, fmt.Errorf("empty route pattern")
	}
	seen := make(map[string]bool, len(segs))
	for _, s := range segs {
		if s == "" {
			return nil, fmt.Errorf("route %q has an empty segment", p)
		}
		if IsParam(s) {
			name := ParamName(s)
			if name == "" || seen[name] {
				return nil, fmt.Errorf("route %q has a bad or duplicate param %q", p, s)
			}
			seen[name] = true
			continue
		}
		if strings.ContainsAny(s, ":%") {
			return nil, fmt.Errorf("route %q has an invalid segment %q", p, s)
		}
	}
	return segs, nil
}

// ValidPath validates a concrete path.
func ValidPath(p string) ([]string, error) {
	segs := SplitPath(p)
	if len(segs) == 0 || segs[0] == "" {
		return nil, fmt.Errorf("empty path")
	}
	for _, s := range segs {
		if s == "" {
			return nil, fmt.Errorf("path %q has an empty segment", p)
		}
	}
	return segs, nil
}

// EncodeParam collapses a path into a single param segment, so an unresolvable
// path can still be carried as one route param ("no/such/route" →
// "no~such~route"). Decoded for display by the not-found page.
func EncodeParam(p string) string {
	return strings.ReplaceAll(strings.ReplaceAll(p, "~", "_"), "/", "~")
}

func DecodeParam(p string) string {
	return strings.ReplaceAll(p, "~", "/")
}

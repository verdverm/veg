package core

import (
	"fmt"
	"strings"
)

// NavigateMsg is how pages request navigation. Pages never mutate shell
// state; the shell handles this message and switches the active page.
type NavigateMsg struct {
	Path   string            // e.g. "agent/sessions"
	Params map[string]string // e.g. {"sid": "mock-1"}
}

// routePattern is a parsed route pattern like "agent/sessions/:sid/chat".
type routePattern struct {
	segments []segment
}

type segment struct {
	value  string
	param  string // set when kind == param
	params bool
}

// parseRoutePattern splits a slash-separated pattern into static and
// parameter (":name") segments.
func parseRoutePattern(pattern string) (routePattern, error) {
	pattern = strings.Trim(pattern, "/")
	if pattern == "" {
		return routePattern{}, fmt.Errorf("empty route pattern")
	}

	var rp routePattern
	for _, part := range strings.Split(pattern, "/") {
		switch {
		case part == "":
			return routePattern{}, fmt.Errorf("route %q has an empty segment", pattern)
		case strings.HasPrefix(part, ":"):
			name := strings.TrimPrefix(part, ":")
			if name == "" {
				return routePattern{}, fmt.Errorf("route %q has an unnamed parameter", pattern)
			}
			rp.segments = append(rp.segments, segment{value: part, param: name, params: true})
		default:
			rp.segments = append(rp.segments, segment{value: part})
		}
	}
	return rp, nil
}

// match attempts to match a path against the pattern, returning typed params
// and whether it matched.
func (rp routePattern) match(path string) (map[string]string, bool) {
	path = strings.Trim(path, "/")
	parts := strings.Split(path, "/")
	if len(parts) != len(rp.segments) {
		return nil, false
	}

	params := map[string]string{}
	for i, seg := range rp.segments {
		if seg.params {
			if parts[i] == "" {
				return nil, false
			}
			params[seg.param] = parts[i]
			continue
		}
		if parts[i] != seg.value {
			return nil, false
		}
	}
	return params, true
}

// Router resolves paths to page factories by registration order (first match
// wins). The shell registers the not-found fallback.
type Router struct {
	routes   []registeredRoute
	notFound func(params map[string]string) Page
}

type registeredRoute struct {
	pattern    routePattern
	factory    func(params map[string]string) Page
	rawPattern string
}

// NewRouter returns an empty router.
func NewRouter() *Router {
	return &Router{}
}

// Register adds a route pattern and page factory. The factory constructs the
// page lazily on first resolve; params come from the matched pattern.
func (r *Router) Register(pattern string, factory func(params map[string]string) Page) error {
	rp, err := parseRoutePattern(pattern)
	if err != nil {
		return err
	}
	r.routes = append(r.routes, registeredRoute{pattern: rp, factory: factory, rawPattern: pattern})
	return nil
}

// Resolve matches path against registered patterns, returning the page and
// its params. When no route matches it returns the notFound page (if set)
// with the bad path as a param.
func (r *Router) Resolve(path string) (Page, map[string]string, error) {
	path = strings.Trim(path, "/")
	if path == "" {
		path = "home"
	}

	for _, route := range r.routes {
		if params, ok := route.pattern.match(path); ok {
			if route.factory == nil {
				return nil, params, fmt.Errorf("route %q has no factory", route.rawPattern)
			}
			return route.factory(params), params, nil
		}
	}

	if r.notFound == nil {
		return nil, nil, fmt.Errorf("no route matches %q", path)
	}
	return r.notFound(map[string]string{"path": path}), map[string]string{"path": path}, nil
}

// Patterns returns the raw registered route patterns (palette + diagnostics).
func (r *Router) Patterns() []string {
	patterns := make([]string, len(r.routes))
	for i, route := range r.routes {
		patterns[i] = route.rawPattern
	}
	return patterns
}

// SetNotFound installs the fallback factory used for unmatched paths.
func (r *Router) SetNotFound(factory func(params map[string]string) Page) {
	r.notFound = factory
}

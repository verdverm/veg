package core

// CurrentPageKey is the retention key of the current route, used by the shell
// to run a page's Init on first show only.
func (r *Router) PageKeyOf() string {
	if r.current.Pattern == "" {
		return ""
	}
	return r.table.PageKey(r.current)
}

package messages

// Component renders one tool's call and response bodies. Every tool has a
// dedicated component living in its own file (tool_exec.go, tool_fs_read.go,
// ...); the renderer asks Lookup for the component by function name instead
// of switching over names itself. A new tool adds its file and a registry
// entry, never a new case somewhere else.
type Component interface {
	// Call renders the call body for one request's arguments. d carries the
	// render options components with variable detail read (fs_write).
	Call(d Deps, args map[string]any) string
	// Response renders one settled result's body from its fields.
	Response(d Deps, resp map[string]any) string
}

// fallbackComponent renders unknown tools: no call body, raw JSON result.
type fallbackComponent struct{}

func (fallbackComponent) Call(_ Deps, _ map[string]any) string        { return "" }
func (fallbackComponent) Response(_ Deps, resp map[string]any) string { return ToolJSON(resp) }

// responseOrJSON is the shared response tail: a component's field layout
// wins, a blank one falls back to raw JSON.
func responseOrJSON(resp map[string]any, extra string) string {
	if extra == "" {
		return ToolJSON(resp)
	}
	return extra
}

// registry maps a function-call name to the component that renders it.
// Tools whose rendering is identical share one component.
var registry = map[string]Component{
	"exec":         execComponent{},
	"fs_read":      fsReadComponent{},
	"fs_write":     fsWriteComponent{},
	"fs_edit":      fsEditComponent{},
	"fs_list":      fsListComponent{},
	"fs_glob":      fsGlobComponent{},
	"fs_grep":      fsGrepComponent{},
	"fs_del":       fsDelComponent{},
	"fs_mkdir":     fsMkdirComponent{},
	"fs_rename":    fsRenameComponent{},
	"fs_copy":      fsCopyComponent{},
	"cache_put":    cacheComponent{},
	"cache_write":  cacheComponent{},
	"cache_remove": cacheComponent{},
	"cache_edit":   cacheComponent{},
}

// Lookup returns the component registered for name, or the fallback for
// unknown tools.
func Lookup(name string) Component {
	if c, ok := registry[name]; ok {
		return c
	}
	return fallbackComponent{}
}

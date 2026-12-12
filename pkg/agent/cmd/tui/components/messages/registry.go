package messages

// registry maps a function-call name to the tool component that renders
// it. Every tool has a dedicated component living in its own file
// (tool_exec.go, tool_fs_read.go, ...). A new tool adds its file and a
// registry entry here, never a switch case somewhere else. Tools whose
// rendering is identical may share one component value.
var registry = map[string]Tool{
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
	"cache_put":    cacheComponent{name: "cache_put"},
	"cache_write":  cacheComponent{name: "cache_write"},
	"cache_remove": cacheComponent{name: "cache_remove"},
	"cache_edit":   cacheComponent{name: "cache_edit"},
}

// Register adds a tool component under its name. Call it from an init in
// the tool's file so registration stays with the implementation.
func Register(t Tool) {
	registry[t.Name()] = t
}

// Lookup returns the component registered for name, or the fallback for
// unknown tools.
func Lookup(name string) Tool {
	if t, ok := registry[name]; ok {
		return t
	}
	return fallbackComponent{name: name}
}

// fallbackComponent renders unknown tools: no call body, raw JSON result.
type fallbackComponent struct {
	name string
}

func (f fallbackComponent) Name() string                              { return f.name }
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

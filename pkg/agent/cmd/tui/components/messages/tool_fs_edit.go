package messages

import "fmt"

// fsEditComponent renders file edits with their +/- diff stats.
type fsEditComponent struct{}

func (fsEditComponent) Call(_ Deps, args map[string]any) string {
	edits, _ := ToolObjects(args["edits"])
	added, removed := toolEditStats(edits)
	return ToolString(args["path"]) + toolInfoStyle.Render(fmt.Sprintf(":+%d/-%d", added, removed))
}

func (fsEditComponent) Response(_ Deps, resp map[string]any) string {
	return responseOrJSON(resp, ToolStatus(resp, "path"))
}

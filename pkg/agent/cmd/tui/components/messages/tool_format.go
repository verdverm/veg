package messages

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sergi/go-diff/diffmatchpatch"
)

// ToolBody renders one result's body through its tool's component. A
// (possibly batched) result body stays per-entry in ToolCall, so results
// arrive here unbatched.
func ToolBody(d Deps, name string, response map[string]any) string {
	return Lookup(name).Response(d, response)
}

// FormatToolCall renders the call body of a (possibly batched) call.
func FormatToolCall(d Deps, name string, args map[string]any) string {
	if requests, ok := ToolObjects(args["requests"]); ok {
		formatted := make([]string, 0, len(requests))
		for _, request := range requests {
			formatted = append(formatted, Lookup(name).Call(d, request))
		}
		return strings.Join(formatted, "\n"+ToolEntryIndent(name))
	}
	return Lookup(name).Call(d, args)
}

// FormatToolResponse renders the body of a (possibly batched) result.
func FormatToolResponse(name string, response map[string]any) string {
	if results, ok := ToolObjects(response["results"]); ok {
		formatted := make([]string, 0, len(results))
		for _, result := range results {
			formatted = append(formatted, ToolBody(Deps{}, name, result))
		}
		return strings.Join(formatted, "\n"+ToolEntryIndent(name))
	}
	return ToolBody(Deps{}, name, response)
}

// ToolObjects decodes a value as a list of objects, reporting whether it was.
func ToolObjects(value any) ([]map[string]any, bool) {
	if value == nil {
		return nil, false
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, false
	}
	var objects []map[string]any
	if err := json.Unmarshal(encoded, &objects); err != nil {
		return nil, false
	}
	return objects, true
}

// LineCount counts a blob's lines, counting a trailing partial line too.
func LineCount(content string) int {
	if content == "" {
		return 0
	}
	lines := strings.Count(content, "\n")
	if !strings.HasSuffix(content, "\n") {
		lines++
	}
	return lines
}

func toolEditStats(edits []map[string]any) (added, removed int) {
	dmp := diffmatchpatch.New()
	for _, edit := range edits {
		diffs := dmp.DiffMain(ToolString(edit["old"]), ToolString(edit["new"]), false)
		for _, diff := range diffs {
			if diff.Type == diffmatchpatch.DiffEqual || diff.Text == "" {
				continue
			}
			lines := strings.Count(diff.Text, "\n")
			if !strings.HasSuffix(diff.Text, "\n") {
				lines++
			}
			switch diff.Type {
			case diffmatchpatch.DiffInsert:
				added += lines
			case diffmatchpatch.DiffDelete:
				removed += lines
			}
		}
	}
	return added, removed
}

// ToolReadRange formats a read's startLine/endLine pair for display.
func ToolReadRange(response map[string]any) string {
	start, _ := ToolNumber(response["startLine"])
	end, _ := ToolNumber(response["endLine"])
	if start == 0 && end == 0 {
		return ":full"
	}
	if start == 0 {
		start = 1
	}
	if end == 0 {
		return fmt.Sprintf(":%d-", start)
	}
	return fmt.Sprintf(":%d-%d", start, end)
}

// ToolNumber decodes a JSON number as an int.
func ToolNumber(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case float64:
		return int(number), true
	case json.Number:
		parsed, err := number.Int64()
		return int(parsed), err == nil
	default:
		return 0, false
	}
}

// ToolStatus joins the non-empty status-ish fields of a result for display.
func ToolStatus(response map[string]any, key string) string {
	fields := []string{ToolString(response[key]), ToolString(response["status"]), ToolString(response["error"])}
	nonempty := fields[:0]
	for _, field := range fields {
		if field != "" {
			nonempty = append(nonempty, field)
		}
	}
	return strings.Join(nonempty, " ")
}

// ToolString renders a JSON value as display text.
func ToolString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

// ToolJSON renders a value compactly when no field layout fits.
func ToolJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

package messages

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sergi/go-diff/diffmatchpatch"
)

// FormatToolCall renders the call body of a (possibly batched) call.
func FormatToolCall(name string, args map[string]any) string {
	if requests, ok := ToolObjects(args["requests"]); ok {
		formatted := make([]string, 0, len(requests))
		for _, request := range requests {
			formatted = append(formatted, FormatSingleToolCall(name, request))
		}
		return strings.Join(formatted, "\n"+ToolEntryIndent(name))
	}
	return FormatSingleToolCall(name, args)
}

// FormatSingleToolCall renders one call's body from its arguments, picking
// out the fields worth showing per tool.
func FormatSingleToolCall(name string, args map[string]any) string {
	switch name {
	case "cache_put", "cache_write", "cache_remove", "cache_edit":
		return ToolString(args["key"])
	case "fs_read":
		return ToolString(args["path"]) + toolInfoStyle.Render(ToolReadRange(args))
	case "fs_write":
		path := ToolString(args["path"])
		lines := LineCount(ToolString(args["content"]))
		return path + toolInfoStyle.Render(fmt.Sprintf(":%d", lines))
	case "fs_list", "fs_del", "fs_mkdir":
		return ToolString(args["path"])
	case "fs_glob":
		return ToolString(args["glob"])
	case "fs_grep":
		return strings.TrimSpace(fmt.Sprintf("%s %s %s", ToolString(args["path"]), ToolString(args["glob"]), ToolString(args["regexp"])))
	case "fs_rename", "fs_copy":
		return strings.TrimSpace(ToolString(args["src"]) + " " + ToolString(args["dst"]))
	case "fs_edit":
		edits, _ := ToolObjects(args["edits"])
		added, removed := toolEditStats(edits)
		return ToolString(args["path"]) + toolInfoStyle.Render(fmt.Sprintf(":+%d/-%d", added, removed))
	case "exec":
		if script := ToolString(args["script"]); script != "" {
			return fmt.Sprintf("`%s`", script)
		}
	}
	return ""
}

// FormatSingleFSWriteCall renders an fs_write call body at the thought
// verbosity: line counts only, a preview, or the full content.
func FormatSingleFSWriteCall(d Deps, args map[string]any) string {
	content := ToolString(args["content"])
	result := ToolString(args["path"]) + toolInfoStyle.Render(fmt.Sprintf(":%d", LineCount(content)))
	if d.ThoughtVerbosity == ThoughtVerbosityLine || content == "" {
		return result
	}
	if d.ThoughtVerbosity == ThoughtVerbosityPreview {
		content = RecentLines(content, 10)
	}
	return result + "\n" + thoughtStyle.Render(content)
}

// FormatToolResponse renders the body of a (possibly batched) result.
func FormatToolResponse(name string, response map[string]any) string {
	if results, ok := ToolObjects(response["results"]); ok {
		formatted := make([]string, 0, len(results))
		for _, result := range results {
			formatted = append(formatted, FormatSingleToolResponse(name, result))
		}
		return strings.Join(formatted, "\n"+ToolEntryIndent(name))
	}
	return FormatSingleToolResponse(name, response)
}

// FormatSingleToolResponse renders one result's body from its fields.
func FormatSingleToolResponse(name string, response map[string]any) string {
	var extra string
	switch name {
	case "cache_put", "cache_write", "cache_remove", "cache_edit":
		extra = ToolStatus(response, "key")
	case "fs_read":
		extra = strings.TrimSpace(fmt.Sprintf("%s%s %s", ToolString(response["path"]), toolInfoStyle.Render(ToolReadRange(response)), ToolStatus(response, "")))
		if response["truncated"] == true {
			extra += " truncated"
		}
		if content := ToolString(response["content"]); content != "" {
			extra += "\n" + content
		}
	case "fs_write", "fs_edit", "fs_del", "fs_mkdir", "fs_rename", "fs_copy":
		extra = ToolStatus(response, "path")
	case "fs_list", "fs_glob", "fs_grep":
		extra = ToolStatus(response, "path")
		if name == "fs_glob" {
			extra = ToolStatus(response, "glob")
		}
		if output := ToolString(response["output"]); output != "" {
			extra += "\n" + output
		}
	case "exec":
		// The status rides in the entry's leading marker slot; repeating it here
		// showed "ok ok 0" on settled calls.
		extra = fmt.Sprintf("%s\n--- stdout ---\n%s\n--- stderr ---\n%s\n--- end ---",
			ToolString(response["exitCode"]),
			ToolString(response["stdout"]), ToolString(response["stderr"]))
		if errText := ToolString(response["error"]); errText != "" {
			extra += "\n" + errText
		}
	}
	if extra == "" {
		return ToolJSON(response)
	}
	return extra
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

package views

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/sergi/go-diff/diffmatchpatch"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

var toolInfoStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
var thoughtStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

// funcStyle colors tool entries, which render inside a turn's rail.
var funcStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))

// failureStyle colors the cross and bang markers, which flag a failed or
// interrupted call against the entry's yellow text.
var failureStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))

type toolVerbosity int

const (
	toolVerbosityCompact toolVerbosity = iota
	toolVerbosityPreview
	toolVerbosityFull
)

func (v toolVerbosity) next() toolVerbosity {
	return (v + 1) % 3
}

type thoughtVerbosity int

const (
	thoughtVerbosityLine thoughtVerbosity = iota
	thoughtVerbosityPreview
	thoughtVerbosityFull
)

func (v thoughtVerbosity) next() thoughtVerbosity {
	return (v + 1) % 3
}

// turnCost previously priced a turn during rendering. Turns are priced in
// computeSessionCosts and read back by anchor event ID.

func formatAgentMessageInfo(m *Model, events []*session.Event, index int, complete bool) string {
	evt := events[index]

	elapsed := messageWorkDuration(events, index)
	marker := iconCheck
	if !complete {
		marker = "…"
		if m.sessionProcessing() {
			marker = m.processingMarker()
		}
	}
	info := []string{infoMsgMarkerStyle.Render(marker)}

	if currEnv := messageEnv(events, index, m.currEnv); currEnv != "" {
		info = append(info, infoEnvStyle.Render(iconEnv+" "+trimEnvRegistry(currEnv)))
	}
	info = append(info, "·")

	if usage := evt.UsageMetadata; usage != nil {
		cacheRead := usage.CachedContentTokenCount
		rate := 0.0
		if usage.PromptTokenCount > 0 {
			rate = float64(cacheRead) / float64(usage.PromptTokenCount) * 100
		}
		info = append(info,
			infoMsgCacheStyle.Render(fmt.Sprintf("cache %s/%s", fmtTokens(cacheRead), fmtTokens(usage.PromptTokenCount))),
			fmt.Sprintf("(%.1f%%)", rate),
			infoMsgDownStyle.Render(fmt.Sprintf("%s %s", iconDown, fmtTokens(usage.CandidatesTokenCount))),
		)
	}
	info = append(info, "·")

	if !complete && m.sessionProcessing() {
		elapsed += time.Since(evt.Timestamp)
	}
	if elapsed > 0 {
		info = append(info, infoMsgDurStyle.Render(fmtDuration(elapsed)))
	}

	// Cumulative [turns:events] counters as of this message, the same pair the
	// session status area reports for the whole session.
	turns := 0
	for i := 0; i <= index && i < len(events); i++ {
		if isPromptEvent(events[i]) {
			turns++
		}
	}
	info = append(info, formatTurnEventCounts(turns, index+1, false))

	info = append(info, "|")
	cost, _ := m.eventCost(evt.ID)
	info = append(info, infoCostStyle.Render("$"+cost))

	return strings.Join(info, " ")
}

// // eventTiming returns the timestamp range covered by the event at index: from
// // the previous event up to and including this one.
// func eventTiming(events []*session.Event, index int) (start, end time.Time) {
// 	if index < 0 || index >= len(events) {
// 		return
// 	}
// 	end = events[index].Timestamp
// 	if index > 0 {
// 		start = events[index-1].Timestamp
// 	}
// 	return
// }

// func (m *Model) sessionProcessing() bool {
// 	return m.activePromptID != "" || len(m.streamingEvents) > 0
// }

// // sessionStartPrompt returns the index of the first user prompt in the session,
// // which is the anchor for the total session timer.
// func sessionStartPrompt(events []*session.Event) int {
// 	for i, evt := range events {
// 		if evt.Author != "user" || evt.Content == nil {
// 			continue
// 		}
// 		for _, part := range evt.Content.Parts {
// 			if part != nil && part.Text != "" {
// 				return i
// 			}
// 		}
// 	}
// 	return -1
// }

// workDelta is the time the event at index spent working: the gap to the
// previous event of the same invocation.
func messageEnv(events []*session.Event, index int, current string) string {
	currEnv := current
	for i := 0; i <= index && i < len(events); i++ {
		if env, ok := events[i].Actions.StateDelta["currEnv"].(string); ok {
			currEnv = env
		}
	}
	return currEnv
}

// trimEnvRegistry drops the scheme and registry host from an environ URI
// for display, leaving "uuid:tag" (plus any query params).
func trimEnvRegistry(uri string) string {
	uri = strings.TrimPrefix(uri, "oci://")
	if i := strings.Index(uri, "/"); i >= 0 {
		return uri[i+1:]
	}
	return uri
}

func messageWorkDuration(events []*session.Event, index int) time.Duration {
	if index < 0 || index >= len(events) {
		return 0
	}
	invocationID := events[index].InvocationID
	var elapsed time.Duration
	for i := 1; i <= index; i++ {
		if events[i].InvocationID == invocationID {
			elapsed += workDelta(events, i)
		}
	}
	return elapsed
}

func workDelta(events []*session.Event, index int) time.Duration {
	if index <= 0 || index >= len(events) {
		return 0
	}
	evt, prev := events[index], events[index-1]
	if evt.InvocationID != prev.InvocationID {
		return 0
	}
	if d := evt.Timestamp.Sub(prev.Timestamp); d > 0 {
		return d
	}
	return 0
}

func (m *Model) sessionProcessing() bool {
	return m.activePromptID != "" || len(m.streamingEvents) > 0
}

func (m *Model) processingMarker() string {
	return m.spinner.View()
}

func formatThoughtMessage(m *Model, text string, streaming bool) string {
	lines := toolLineCount(text)
	marker := iconCheck
	if streaming {
		marker = m.processingMarker()
	}
	body := fmt.Sprintf("%s thinking... %d lines", marker, lines)
	if m.thoughtVerbosity != thoughtVerbosityLine && text != "" {
		visible := text
		if m.thoughtVerbosity == thoughtVerbosityPreview {
			visible = recentLines(text, 10)
		}
		body += "\n" + visible
	}
	return thoughtStyle.Render(body) + "\n"
}

func recentLines(text string, count int) string {
	text = strings.TrimSuffix(text, "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > count {
		lines = lines[len(lines)-count:]
	}
	return strings.Join(lines, "\n")
}

func formatToolMessage(m *Model, style lipgloss.Style, call *genai.FunctionCall, response *genai.FunctionResponse, interrupted bool) string {
	// Logical entries pair request i with result i. Rendering builds the
	// entry list directly so a batched call shows one marker per entry
	// instead of stacking every spinner or check on the first line.
	requests, batched := toolObjects(call.Args["requests"])
	callBody := func(args map[string]any) string {
		if call.Name == "fs_write" {
			return formatSingleFSWriteCall(m, args)
		}
		return formatSingleToolCall(call.Name, args)
	}
	var callEntries []string
	if batched && len(requests) > 0 {
		for _, req := range requests {
			callEntries = append(callEntries, callBody(req))
		}
	} else {
		callEntries = []string{callBody(call.Args)}
	}

	var respEntries []string
	if response != nil && m.toolVerbosity != toolVerbosityCompact {
		// Format each result on its own so no joined-body splitting is
		// needed: entry i pairs with result i directly.
		if results, ok := toolObjects(response.Response["results"]); ok && len(results) > 0 {
			for _, result := range results {
				body := formatSingleToolResponse(response.Name, result)
				if m.toolVerbosity == toolVerbosityPreview {
					body = previewToolOutput(body)
				}
				respEntries = append(respEntries, body)
			}
		} else if joined := formatToolResponse(response.Name, response.Response); joined != "" {
			if m.toolVerbosity == toolVerbosityPreview {
				joined = previewToolOutput(joined)
			}
			respEntries = []string{joined}
		}
	}

	nEntries := max(len(callEntries), len(respEntries))
	if nEntries == 0 {
		nEntries = 1
	}
	// The header rides with the first entry that has a call body; results
	// alone render without one.
	headerAt := -1
	for i := range nEntries {
		if i < len(callEntries) && callEntries[i] != "" {
			headerAt = i
			break
		}
	}
	entryMarker := func(i int) string {
		switch {
		case interrupted:
			return failureStyle.Render(iconBang)
		case response != nil:
			results, hasResults := toolObjects(response.Response["results"])
			if hasResults && i < len(results) {
				return toolResultMarker(results[i])
			}
			if !batched || len(requests) != nEntries {
				return toolResultMarker(response.Response)
			}
			// Batched call whose results ran out before its requests.
			return ""
		default:
			if progress, ok := m.chat.toolProgress[call.ID]; ok && progress[i] != "" {
				return toolProgressMarker(progress[i], m.processingMarker())
			}
			return m.processingMarker()
		}
	}

	header := ""
	if headerAt >= 0 {
		header = style.Render("┃"+call.Name) + ": "
	}
	var entries []string
	for i := 0; i < nEntries; i++ {
		marker := entryMarker(i)
		if marker == "" && i >= len(callEntries) && i >= len(respEntries) {
			// Nothing to show for this slot; keep it out of the render.
			continue
		}
		body := []string{}
		if i < len(callEntries) && callEntries[i] != "" {
			body = append(body, callEntries[i])
		}
		if i < len(respEntries) && respEntries[i] != "" {
			body = append(body, strings.Split(respEntries[i], "\n")...)
		}
		if len(body) == 0 {
			entries = append(entries, marker+" "+strings.TrimSuffix(header, ": "))
			continue
		}
		// The marker leads the entry's first line.
		if headerAt == i {
			// The tool name rides on that line too: marker, then
			// "┃name:", then the body.
			body[0] = marker + " " + header + body[0]
		} else if marker != "" {
			body[0] = marker + " " + body[0]
		}
		entries = append(entries, strings.Join(body, "\n"))
	}
	if len(entries) == 0 {
		return formatToolEntry(style, call.Name, "", entryMarker(0))
	}
	// The header rides with its entry; every entry gets its own line.
	return strings.Join(entries, "\n") + "\n"
}

// toolProgressMarker maps a live progress status to its glyph: spinner while
// running, cross on failure. Progress strings never render raw.
func toolProgressMarker(status, pending string) string {
	if s := strings.ToLower(status); strings.Contains(s, "fail") || strings.Contains(s, "error") {
		return failureStyle.Render(iconCross)
	}
	return pending
}

// toolResultMarker maps a settled result to its glyph: a red cross for a
// failed status, nonzero exit code, or error field; a check otherwise.
func toolResultMarker(result map[string]any) string {
	if s := toolString(result["status"]); s != "" && s != "ok" && s != "success" {
		return failureStyle.Render(iconCross)
	}
	if code, ok := toolNumber(result["exitCode"]); ok && code != 0 {
		return failureStyle.Render(iconCross)
	}
	if toolString(result["error"]) != "" {
		return failureStyle.Render(iconCross)
	}
	return iconCheck
}

func formatStandaloneToolResponse(m *Model, style lipgloss.Style, response *genai.FunctionResponse) string {
	if m.toolVerbosity == toolVerbosityCompact {
		return formatToolEntry(style, response.Name, "", "")
	}
	output := formatToolResponse(response.Name, response.Response)
	if m.toolVerbosity == toolVerbosityPreview {
		output = previewToolOutput(output)
	}
	return formatToolEntry(style, response.Name, output, "")
}

func toolEntryIndent(name string) string {
	return strings.Repeat(" ", len("┃"+name+": "))
}

// formatToolEntry renders one entry with the marker leading: "⣾ ┃name:
// extra" pending, "┐ ┃name: extra" settled. No indent: the marker occupies the
// first columns and the bar follows it.
func formatToolEntry(style lipgloss.Style, name, extra, marker string) string {
	prefix := ""
	if marker != "" {
		prefix = marker + " "
	}
	if extra == "" {
		return fmt.Sprintf("%s%s\n", prefix, style.Render("┃"+name))
	}
	return fmt.Sprintf("%s%s: %s\n", prefix, style.Render("┃"+name), extra)
}

func previewToolOutput(output string) string {
	const maxLines = 12
	const maxRunes = 2000

	runes := []rune(output)
	truncated := false
	if len(runes) > maxRunes {
		output = string(runes[:maxRunes])
		truncated = true
	}
	lines := strings.Split(output, "\n")
	if len(lines) > maxLines {
		output = strings.Join(lines[:maxLines], "\n")
		truncated = true
	}
	if truncated {
		output += "\n... output truncated; ctrl+o for full output"
	}
	return output
}

func formatToolCall(name string, args map[string]any) string {
	if requests, ok := toolObjects(args["requests"]); ok {
		formatted := make([]string, 0, len(requests))
		for _, request := range requests {
			formatted = append(formatted, formatSingleToolCall(name, request))
		}
		return strings.Join(formatted, "\n"+toolEntryIndent(name))
	}
	return formatSingleToolCall(name, args)
}

func formatFSWriteCall(m *Model, args map[string]any) string {
	if requests, ok := toolObjects(args["requests"]); ok {
		formatted := make([]string, 0, len(requests))
		for _, request := range requests {
			formatted = append(formatted, formatSingleFSWriteCall(m, request))
		}
		return strings.Join(formatted, "\n"+toolEntryIndent("fs_write"))
	}
	return formatSingleFSWriteCall(m, args)
}

func formatSingleFSWriteCall(m *Model, args map[string]any) string {
	content := toolString(args["content"])
	result := toolString(args["path"]) + toolInfoStyle.Render(fmt.Sprintf(":%d", toolLineCount(content)))
	if m.thoughtVerbosity == thoughtVerbosityLine || content == "" {
		return result
	}
	if m.thoughtVerbosity == thoughtVerbosityPreview {
		content = recentLines(content, 10)
	}
	return result + "\n" + thoughtStyle.Render(content)
}

func formatSingleToolCall(name string, args map[string]any) string {
	switch name {
	case "cache_put", "cache_write", "cache_remove", "cache_edit":
		return toolString(args["key"])
	case "fs_read":
		return toolString(args["path"]) + toolInfoStyle.Render(toolReadRange(args))
	case "fs_write":
		path := toolString(args["path"])
		lines := toolLineCount(toolString(args["content"]))
		return path + toolInfoStyle.Render(fmt.Sprintf(":%d", lines))
	case "fs_list", "fs_del", "fs_mkdir":
		return toolString(args["path"])
	case "fs_glob":
		return toolString(args["glob"])
	case "fs_grep":
		return strings.TrimSpace(fmt.Sprintf("%s %s %s", toolString(args["path"]), toolString(args["glob"]), toolString(args["regexp"])))
	case "fs_rename", "fs_copy":
		return strings.TrimSpace(toolString(args["src"]) + " " + toolString(args["dst"]))
	case "fs_edit":
		edits, _ := toolObjects(args["edits"])
		added, removed := toolEditStats(edits)
		return toolString(args["path"]) + toolInfoStyle.Render(fmt.Sprintf(":+%d/-%d", added, removed))
	case "exec":
		if script := toolString(args["script"]); script != "" {
			return fmt.Sprintf("`%s`", script)
		}
	}
	return ""
}

func formatToolResponse(name string, response map[string]any) string {
	if results, ok := toolObjects(response["results"]); ok {
		formatted := make([]string, 0, len(results))
		for _, result := range results {
			formatted = append(formatted, formatSingleToolResponse(name, result))
		}
		return strings.Join(formatted, "\n"+toolEntryIndent(name))
	}
	return formatSingleToolResponse(name, response)
}

func formatSingleToolResponse(name string, response map[string]any) string {
	var extra string
	switch name {
	case "cache_put", "cache_write", "cache_remove", "cache_edit":
		extra = toolStatus(response, "key")
	case "fs_read":
		extra = strings.TrimSpace(fmt.Sprintf("%s%s %s", toolString(response["path"]), toolInfoStyle.Render(toolReadRange(response)), toolStatus(response, "")))
		if response["truncated"] == true {
			extra += " truncated"
		}
		if content := toolString(response["content"]); content != "" {
			extra += "\n" + content
		}
	case "fs_write", "fs_edit", "fs_del", "fs_mkdir", "fs_rename", "fs_copy":
		extra = toolStatus(response, "path")
	case "fs_list", "fs_glob", "fs_grep":
		extra = toolStatus(response, "path")
		if name == "fs_glob" {
			extra = toolStatus(response, "glob")
		}
		if output := toolString(response["output"]); output != "" {
			extra += "\n" + output
		}
	case "exec":
		// The status rides in the entry's leading marker slot; repeating it here
		// showed "ok ok 0" on settled calls.
		extra = fmt.Sprintf("%s\n--- stdout ---\n%s\n--- stderr ---\n%s\n--- end ---",
			toolString(response["exitCode"]),
			toolString(response["stdout"]), toolString(response["stderr"]))
		if errText := toolString(response["error"]); errText != "" {
			extra += "\n" + errText
		}
	}
	if extra == "" {
		return toolJSON(response)
	}
	return extra
}

func toolObjects(value any) ([]map[string]any, bool) {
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

func toolLineCount(content string) int {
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
		diffs := dmp.DiffMain(toolString(edit["old"]), toolString(edit["new"]), false)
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

func toolReadRange(response map[string]any) string {
	start, _ := toolNumber(response["startLine"])
	end, _ := toolNumber(response["endLine"])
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

func toolNumber(value any) (int, bool) {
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

func toolStatus(response map[string]any, key string) string {
	fields := []string{toolString(response[key]), toolString(response["status"]), toolString(response["error"])}
	nonempty := fields[:0]
	for _, field := range fields {
		if field != "" {
			nonempty = append(nonempty, field)
		}
	}
	return strings.Join(nonempty, " ")
}

func toolString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func toolJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

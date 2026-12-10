package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"
	"github.com/sergi/go-diff/diffmatchpatch"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

var toolInfoStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
var thoughtStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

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

func renderMessages(m *Model) []string {
	events := m.chatEvents()
	userStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("4"))
	agentStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	funcStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	glam, _ := glamour.NewTermRenderer(
		glamour.WithStylePath("dark"),
		glamour.WithWordWrap(m.subwidth),
	)

	calls := make(map[string]*genai.FunctionCall)
	responses := make(map[string]*genai.FunctionResponse)
	for _, evt := range events {
		if evt.Content == nil {
			continue
		}
		for _, part := range evt.Content.Parts {
			if part == nil {
				continue
			}
			if part.FunctionCall != nil && part.FunctionCall.ID != "" {
				calls[part.FunctionCall.ID] = part.FunctionCall
			}
			if part.FunctionResponse != nil && part.FunctionResponse.ID != "" {
				responses[part.FunctionResponse.ID] = part.FunctionResponse
			}
		}
	}

	msgs := make([]string, 0, len(events))
	turns := completedTurns(m, events)
	turnOfEvent := make(map[int]int)
	for ti, tr := range turns {
		for i := tr.promptIdx + 1; i <= tr.endIdx; i++ {
			turnOfEvent[i] = ti
		}
	}
	lastTurnMsg := make(map[int]int)
	for i, evt := range events {
		pos := fmt.Sprintf("[%d]", i)
		complete := !evt.Partial

		var author, body string
		if evt.Author == "user" {
			author = userStyle.Render(evt.Author)
		} else {
			author = agentStyle.Render(evt.Author)
		}
		if evt.Content == nil {
			continue
		}
		for _, part := range evt.Content.Parts {
			if part == nil {
				continue
			}
			if part.Thought && part.Text != "" {
				body += formatThoughtMessage(m, part.Text, evt.Partial)
			} else if part.Text != "" {
				out, err := glam.Render(part.Text)
				if err != nil {
					body += part.Text + "\n"
				} else {
					body += out + "\n"
				}
			}
			if part.FunctionCall != nil {
				r := part.FunctionCall
				response := responses[r.ID]
				if response == nil {
					complete = false
				}
				body += formatToolMessage(m, funcStyle, r, response)
			}
			if part.FunctionResponse != nil {
				r := part.FunctionResponse
				// Only an ID match hides a call's entry. Name matching would let
				// one response of a repeated tool (e.g. several exec calls) drop
				// entries for the others and swallow genuine orphan responses.
				if calls[r.ID] != nil {
					continue
				}
				body += formatStandaloneToolResponse(m, funcStyle, r)
			}
		}
		body = strings.TrimSuffix(body, "\n")
		if body == "" {
			continue
		}

		messageInfo := ""
		if evt.Author != "user" {
			messageInfo = formatAgentMessageInfo(m, events, i, complete)
		}
		msg := fmt.Sprintf("%-6s%s:\n%s\n", pos, author, body)
		if messageInfo != "" {
			msg += "\n  " + messageInfo + "\n\n"
		}
		msgs = append(msgs, msg)
		// Track the last rendered agent message per turn; the turn summary
		// attaches there. Events skipped above (empty body) must not anchor it.
		if ti, ok := turnOfEvent[i]; ok && evt.Author != "user" {
			lastTurnMsg[ti] = len(msgs) - 1
		}
	}

	for ti, tr := range turns {
		pos, ok := lastTurnMsg[ti]
		if !ok {
			continue
		}
		line := m.turnInfoLine(events, tr)
		if line != "" {
			line = infoTurnStatsStyle.Render(line)
		}
		// The cost glyph and amount share the cost color, as they do in the
		// session info area.
		if cost, ok := m.turnCost(eventID(events, tr.lastAgentIdx)); ok {
			costSeg := infoCostStyle.Render("$" + cost)
			if line == "" {
				line = costSeg
			} else {
				line += " · " + costSeg
			}
		}
		if line == "" {
			continue
		}
		msgs[pos] = strings.TrimSuffix(msgs[pos], "\n\n") + "\n  " + line + "\n\n"
	}

	return msgs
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

func formatToolMessage(m *Model, style lipgloss.Style, call *genai.FunctionCall, response *genai.FunctionResponse) string {
	extra := formatToolCall(call.Name, call.Args)
	if call.Name == "fs_write" {
		extra = formatFSWriteCall(m, call.Args)
	}
	// Only the first line of an entry carries the tool status; interior lines
	// (multi-line script bodies, fs_write content) stay untouched.
	first, rest, hasMore := strings.Cut(extra, "\n")
	first = appendToolStatuses(first, response, m.processingMarker(), m.chat.toolProgress[call.ID], toolCallEntryCount(call))
	if hasMore {
		extra = first + "\n" + rest
	} else {
		extra = first
	}
	if response != nil && m.toolVerbosity != toolVerbosityCompact {
		output := formatToolResponse(response.Name, response.Response)
		if m.toolVerbosity == toolVerbosityPreview {
			output = previewToolOutput(output)
		}
		if extra != "" && output != "" {
			extra += "\n"
		}
		extra += output
	}
	return formatToolEntry(style, call.Name, extra)
}

// toolCallEntryCount counts the logical entries of a batched tool call's args
// (the "requests" array), falling back to 1 for single-entry calls. Statuses
// are per-entry, not per rendered line.
func toolCallEntryCount(call *genai.FunctionCall) int {
	if requests, ok := toolObjects(call.Args["requests"]); ok && len(requests) > 0 {
		return len(requests)
	}
	return 1
}

// appendToolStatuses appends the pending spinner or the settled status of the
// single-entry extra line. Batched tools get their per-script statuses from
// the response (or live progress) on the caller side, not here.
func appendToolStatuses(extra string, response *genai.FunctionResponse, pending string, progress map[int]string, nEntries int) string {
	if nEntries > 1 {
		statuses := make([]string, nEntries)
		for i := range statuses {
			if response != nil {
				if results, ok := toolObjects(response.Response["results"]); ok && i < len(results) {
					statuses[i] = toolString(results[i]["status"])
				}
				continue
			}
			if progress != nil && progress[i] != "" {
				statuses[i] = progress[i]
				continue
			}
			statuses[i] = pending
		}
		return extra + " " + strings.Join(statuses, " ")
	}

	status := pending
	if response != nil {
		status = toolString(response.Response["status"])
	} else if progress != nil {
		if live := progress[0]; live != "" {
			status = live
		}
	}
	if status != "" {
		extra += " " + status
	}
	return extra
}

func formatStandaloneToolResponse(m *Model, style lipgloss.Style, response *genai.FunctionResponse) string {
	if m.toolVerbosity == toolVerbosityCompact {
		return formatToolEntry(style, response.Name, "")
	}
	output := formatToolResponse(response.Name, response.Response)
	if m.toolVerbosity == toolVerbosityPreview {
		output = previewToolOutput(output)
	}
	return formatToolEntry(style, response.Name, output)
}

func toolEntryIndent(name string) string {
	return strings.Repeat(" ", len("  ┃"+name+": "))
}

func formatToolEntry(style lipgloss.Style, name, extra string) string {
	if extra == "" {
		return fmt.Sprintf("  %s\n", style.Render("┃"+name))
	}
	return fmt.Sprintf("  %s: %s\n", style.Render("┃"+name), extra)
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
		extra = fmt.Sprintf("%s %s\n--- stdout ---\n%s\n--- stderr ---\n%s\n--- end ---",
			toolString(response["status"]), toolString(response["exitCode"]),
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

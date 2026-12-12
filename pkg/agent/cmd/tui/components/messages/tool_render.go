package messages

import (
	"strings"
)

// render builds the entry list. A batched call shows one entry per request,
// each paired with the result at the same position; an unbatched call is one
// entry. The header (marker, bar, name) rides on the first entry that has a
// call body; results-only renders (orphan responses) have no header.
func (t *ToolPart) render() string {
	name := t.tool.Name()

	var requests, results []map[string]any
	if t.call != nil {
		requests, _ = ToolObjects(t.call.Args["requests"])
	}
	if t.response != nil {
		results, _ = ToolObjects(t.response.Response["results"])
	}
	batched := len(requests) > 0

	nEntries := max(len(requests), len(results), 1)
	if t.call != nil && !batched {
		nEntries = 1
	}

	var entries []string
	for i := range nEntries {
		marker := t.entryMarker(i, results, batched)
		body := t.entryBody(i, requests, results, batched)
		if body == "" && marker == "" {
			// A batched request whose result ran out before its requests:
			// nothing to show for this slot, keep it out of the render.
			continue
		}
		header := i == 0 || (t.call == nil && len(results) == 0)
		if header && body != "" {
			body = t.styles.ToolName.Render("┃"+name) + ": " + body
		} else if header {
			body = t.styles.ToolName.Render("┃" + name)
		}
		if marker != "" {
			body = marker + " " + body
		}
		entries = append(entries, body)
	}
	if len(entries) == 0 {
		return t.styles.ToolName.Render("┃"+name) + "\n"
	}
	return strings.Join(entries, "\n") + "\n"
}

// entryMarker is the glyph leading entry i: a bang when the call was
// interrupted, a cross for a failed result, a check for a settled one, a
// spinner (or a progress-derived glyph) while pending.
func (t *ToolPart) entryMarker(i int, results []map[string]any, batched bool) string {
	switch {
	case t.interrupted:
		return t.styles.Failure.Render(IconBang)
	case t.response != nil:
		if i < len(results) {
			return t.resultMarker(results[i])
		}
		if batched {
			return ""
		}
		return t.resultMarker(t.response.Response)
	case t.call == nil:
		return ""
	}
	if status, ok := t.progress[i]; ok && status != "" {
		return t.progressMarker(status)
	}
	return t.deps.Spinner()
}

// resultMarker maps a settled result to its glyph: a cross for a failed
// status, nonzero exit code, or error field; a check otherwise.
func (t *ToolPart) resultMarker(result map[string]any) string {
	if s := ToolString(result["status"]); s != "" && s != "ok" && s != "success" {
		return t.styles.Failure.Render(IconCross)
	}
	if code, ok := ToolNumber(result["exitCode"]); ok && code != 0 {
		return t.styles.Failure.Render(IconCross)
	}
	if ToolString(result["error"]) != "" {
		return t.styles.Failure.Render(IconCross)
	}
	return IconCheck
}

// progressMarker maps a live progress status to its glyph: spinner while
// running, cross on failure. Progress strings never render raw.
func (t *ToolPart) progressMarker(status string) string {
	if s := strings.ToLower(status); strings.Contains(s, "fail") || strings.Contains(s, "error") {
		return t.styles.Failure.Render(IconCross)
	}
	return t.deps.Spinner()
}

// entryBody composes the call body and the response body of entry i.
func (t *ToolPart) entryBody(i int, requests, results []map[string]any, batched bool) string {
	var body []string
	if t.call != nil && (!batched || i < len(requests)) {
		args := t.call.Args
		if batched {
			args = requests[i]
		}
		if call := t.tool.Call(t.deps, args); call != "" {
			body = append(body, call)
		}
	}
	if t.response != nil && t.deps.ToolVerbosity != ToolVerbosityCompact {
		resp := t.response.Response
		if batched {
			resp = nil
			if i < len(results) {
				resp = results[i]
			}
		}
		if resp != nil {
			out := t.tool.Response(t.deps, resp)
			if out == "" {
				out = ToolJSON(resp)
			}
			if t.deps.ToolVerbosity == ToolVerbosityPreview {
				out = PreviewToolOutput(out)
			}
			body = append(body, strings.Split(out, "\n")...)
		}
	}
	return strings.Join(body, "\n")
}

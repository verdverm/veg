package messages

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// fsWriteComponent renders file writes. Its call body varies with thought
// verbosity: line counts only, a preview of the tail, or the full content.
type fsWriteComponent struct {
	toolBase
}

func NewFsWriteComponent() Tool {
	return &fsWriteComponent{toolBase: toolBase{name: "fs_write"}}
}

func (c *fsWriteComponent) Init() tea.Cmd { return nil }

func (c *fsWriteComponent) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case CallMsg:
		c.absorbRequests(msg.Call.Args)
		if requests, ok := ToolObjects(msg.Call.Args["requests"]); ok {
			for i, req := range requests {
				c.ensureEntries(i)
				c.entries[i].callBody = c.writeCall(req)
			}
		} else {
			c.ensureEntries(0)
			c.entries[0].callBody = c.writeCall(msg.Call.Args)
		}
	case ResponseMsg:
		resp := msg.Response.Response
		if results, ok := resultsOf(resp); ok {
			for i, result := range results {
				c.settle(i, result)
				c.entries[i].respBody = strings.Split(writeResult(result), "\n")
			}
			return c, nil
		}
		c.settle(0, resp)
		c.ensureEntries(0)
		c.entries[0].respBody = strings.Split(writeResult(resp), "\n")
	case ProgressMsg:
		if len(c.entries) > msg.Index {
			c.entries[msg.Index].progress = msg.Status
		}
	case InterruptMsg:
		c.interrupted = true
	}
	return c, nil
}

func (c *fsWriteComponent) writeCall(args map[string]any) string {
	content := ToolString(args["content"])
	result := ToolString(args["path"]) + toolInfoStyle.Render(fmt.Sprintf(":%d", LineCount(content)))
	if c.thoughtVerbosity == ThoughtVerbosityLine || content == "" {
		return result
	}
	if c.thoughtVerbosity == ThoughtVerbosityPreview {
		content = RecentLines(content, 10)
	}
	return result + "\n" + thoughtStyle.Render(content)
}

func writeResult(resp map[string]any) string {
	extra := ToolStatus(resp, "path")
	if extra == "" {
		return ToolJSON(resp)
	}
	return extra
}

func (c *fsWriteComponent) View() tea.View { return tea.NewView(c.Render()) }

func (c *fsWriteComponent) Render() string {
	if len(c.entries) == 0 {
		c.ensureEntries(0)
	}
	var lines []string
	for _, e := range c.entries {
		marker := c.marker(e)
		entry := []string{}
		if e.callBody != "" {
			entry = append(entry, e.callBody)
		}
		if len(e.respBody) > 0 && c.toolVerbosity != ToolVerbosityCompact {
			body := strings.Join(e.respBody, "\n")
			if c.toolVerbosity == ToolVerbosityPreview {
				body = PreviewToolOutput(body)
			}
			entry = append(entry, strings.Split(body, "\n")...)
		}
		if len(entry) == 0 {
			lines = append(lines, marker+" "+funcStyle.Render("\u2503fs_write")+": "+e.callBody)
			continue
		}
		entry[0] = marker + " " + funcStyle.Render("\u2503fs_write") + ": " + entry[0]
		lines = append(lines, strings.Join(entry, "\n"))
	}
	return strings.Join(lines, "\n") + "\n"
}

func (c *fsWriteComponent) marker(e *entry) string {
	switch {
	case c.interrupted:
		return failureStyle.Render(IconBang)
	case e.settled && e.failed:
		return failureStyle.Render(IconCross)
	case e.settled:
		return IconCheck
	case e.progress != "":
		return progressMarker(e.progress)
	}
	return c.spinner()
}

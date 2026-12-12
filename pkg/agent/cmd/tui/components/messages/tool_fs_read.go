package messages

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// fsReadComponent renders file reads: the path with its line range leads,
// the settled result shows the range, status, truncation flag, then the
// content when present.
type fsReadComponent struct {
	toolBase
}

func NewFsReadComponent() Tool {
	return &fsReadComponent{toolBase: toolBase{name: "fs_read"}}
}

func (c *fsReadComponent) Init() tea.Cmd { return nil }

func (c *fsReadComponent) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case CallMsg:
		c.absorbRequests(msg.Call.Args)
		if requests, ok := ToolObjects(msg.Call.Args["requests"]); ok {
			for i, req := range requests {
				c.ensureEntries(i)
				c.entries[i].callBody = ToolString(req["path"]) + toolInfoStyle.Render(ToolReadRange(req))
			}
		} else {
			c.ensureEntries(0)
			c.entries[0].callBody = ToolString(msg.Call.Args["path"]) + toolInfoStyle.Render(ToolReadRange(msg.Call.Args))
		}
	case ResponseMsg:
		resp := msg.Response.Response
		if results, ok := resultsOf(resp); ok {
			for i, result := range results {
				c.settle(i, result)
				c.entries[i].respBody = strings.Split(readResult(result), "\n")
			}
			return c, nil
		}
		c.settle(0, resp)
		c.ensureEntries(0)
		c.entries[0].respBody = strings.Split(readResult(resp), "\n")
	case ProgressMsg:
		if len(c.entries) > msg.Index {
			c.entries[msg.Index].progress = msg.Status
		}
	case InterruptMsg:
		c.interrupted = true
	}
	return c, nil
}

func readResult(resp map[string]any) string {
	extra := strings.TrimSpace(fmt.Sprintf("%s%s %s", ToolString(resp["path"]), toolInfoStyle.Render(ToolReadRange(resp)), ToolStatus(resp, "")))
	if resp["truncated"] == true {
		extra += " truncated"
	}
	if content := ToolString(resp["content"]); content != "" {
		extra += "\n" + content
	}
	if extra == "" {
		return ToolJSON(resp)
	}
	return extra
}

func (c *fsReadComponent) View() tea.View { return tea.NewView(c.Render()) }

func (c *fsReadComponent) Render() string {
	if len(c.entries) == 0 {
		c.ensureEntries(0)
	}
	var lines []string
	for _, e := range c.entries {
		marker := c.marker(e)
		if c.toolVerbosity == ToolVerbosityCompact && e.settled {
			lines = append(lines, marker+" "+funcStyle.Render("\u2503fs_read")+": "+e.callBody)
			continue
		}
		body := strings.Join(e.respBody, "\n")
		if c.toolVerbosity == ToolVerbosityPreview && body != "" {
			body = PreviewToolOutput(body)
		}
		entry := []string{}
		if e.callBody != "" {
			entry = append(entry, e.callBody)
		}
		if body != "" {
			entry = append(entry, strings.Split(body, "\n")...)
		}
		if len(entry) == 0 {
			lines = append(lines, marker+" "+funcStyle.Render("\u2503fs_read")+": "+e.callBody)
			continue
		}
		entry[0] = marker + " " + funcStyle.Render("\u2503fs_read") + ": " + entry[0]
		lines = append(lines, strings.Join(entry, "\n"))
	}
	return strings.Join(lines, "\n") + "\n"
}

func (c *fsReadComponent) marker(e *entry) string {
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

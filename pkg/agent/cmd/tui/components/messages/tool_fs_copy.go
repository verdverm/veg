package messages

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// fsCopyComponent renders copies: "src dst" leads, the settled result shows
// the status.
type fsCopyComponent struct {
	toolBase
}

func NewFsCopyComponent() Tool {
	return &fsCopyComponent{toolBase: toolBase{name: "fs_copy"}}
}

func (c *fsCopyComponent) Init() tea.Cmd { return nil }

func (c *fsCopyComponent) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case CallMsg:
		c.absorbRequests(msg.Call.Args)
		if requests, ok := ToolObjects(msg.Call.Args["requests"]); ok {
			for i, req := range requests {
				c.ensureEntries(i)
				c.entries[i].callBody = strings.TrimSpace(ToolString(req["src"]) + " " + ToolString(req["dst"]))
			}
		} else {
			c.ensureEntries(0)
			c.entries[0].callBody = strings.TrimSpace(ToolString(msg.Call.Args["src"]) + " " + ToolString(msg.Call.Args["dst"]))
		}
	case ResponseMsg:
		resp := msg.Response.Response
		if results, ok := resultsOf(resp); ok {
			for i, result := range results {
				c.settle(i, result)
				c.entries[i].respBody = []string{ToolStatus(result, "path")}
			}
			return c, nil
		}
		c.settle(0, resp)
		c.ensureEntries(0)
		c.entries[0].respBody = []string{ToolStatus(resp, "path")}
	case ProgressMsg:
		if len(c.entries) > msg.Index {
			c.entries[msg.Index].progress = msg.Status
		}
	case InterruptMsg:
		c.interrupted = true
	}
	return c, nil
}

func (c *fsCopyComponent) View() tea.View { return tea.NewView(c.Render()) }

func (c *fsCopyComponent) Render() string {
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
			entry = append(entry, strings.Split(strings.Join(e.respBody, "\n"), "\n")...)
		}
		if len(entry) == 0 {
			lines = append(lines, marker+" "+funcStyle.Render("\u2503fs_copy")+": "+e.callBody)
			continue
		}
		entry[0] = marker + " " + funcStyle.Render("\u2503fs_copy") + ": " + entry[0]
		lines = append(lines, strings.Join(entry, "\n"))
	}
	return strings.Join(lines, "\n") + "\n"
}

func (c *fsCopyComponent) marker(e *entry) string {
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

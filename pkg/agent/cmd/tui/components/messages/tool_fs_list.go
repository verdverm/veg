package messages

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// fsListComponent renders directory listings: path leads, the settled result
// shows the path and listing output.
type fsListComponent struct {
	toolBase
}

func NewFsListComponent() Tool {
	return &fsListComponent{toolBase: toolBase{name: "fs_list"}}
}

func (c *fsListComponent) Init() tea.Cmd { return nil }

func (c *fsListComponent) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case CallMsg:
		c.absorbRequests(msg.Call.Args)
		if requests, ok := ToolObjects(msg.Call.Args["requests"]); ok {
			for i, req := range requests {
				c.ensureEntries(i)
				c.entries[i].callBody = ToolString(req["path"])
			}
		} else {
			c.ensureEntries(0)
			c.entries[0].callBody = ToolString(msg.Call.Args["path"])
		}
	case ResponseMsg:
		resp := msg.Response.Response
		if results, ok := resultsOf(resp); ok {
			for i, result := range results {
				c.settle(i, result)
				c.entries[i].respBody = listBody(result)
			}
			return c, nil
		}
		c.settle(0, resp)
		c.ensureEntries(0)
		c.entries[0].respBody = listBody(resp)
	case ProgressMsg:
		if len(c.entries) > msg.Index {
			c.entries[msg.Index].progress = msg.Status
		}
	case InterruptMsg:
		c.interrupted = true
	}
	return c, nil
}

func listBody(resp map[string]any) []string {
	var out []string
	if head := ToolStatus(resp, "path"); head != "" {
		out = append(out, head)
	}
	if output := ToolString(resp["output"]); output != "" {
		out = append(out, strings.Split(output, "\n")...)
	}
	if len(out) == 0 {
		return strings.Split(ToolJSON(resp), "\n")
	}
	return out
}

func (c *fsListComponent) View() tea.View { return tea.NewView(c.Render()) }

func (c *fsListComponent) Render() string {
	if len(c.entries) == 0 {
		c.ensureEntries(0)
	}
	var lines []string
	for _, e := range c.entries {
		marker := c.marker(e)
		body := []string{}
		if e.callBody != "" {
			body = append(body, e.callBody)
		}
		if len(e.respBody) > 0 && c.toolVerbosity != ToolVerbosityCompact {
			joined := strings.Join(e.respBody, "\n")
			if c.toolVerbosity == ToolVerbosityPreview {
				joined = PreviewToolOutput(joined)
			}
			body = append(body, strings.Split(joined, "\n")...)
		}
		if len(body) == 0 {
			lines = append(lines, marker+" "+funcStyle.Render("\u2503fs_list")+": "+e.callBody)
			continue
		}
		body[0] = marker + " " + funcStyle.Render("\u2503fs_list") + ": " + body[0]
		lines = append(lines, strings.Join(body, "\n"))
	}
	return strings.Join(lines, "\n") + "\n"
}

func (c *fsListComponent) marker(e *entry) string {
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

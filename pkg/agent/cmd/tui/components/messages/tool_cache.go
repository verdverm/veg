package messages

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// cacheComponent renders cache put/write/remove/edit calls: the key leads,
// the settled result shows the status. The four names share this component
// because their arguments and results are identical; each is still
// constructed by name through newTool.
type cacheComponent struct {
	toolBase
}

func NewCacheComponent(name string) Tool {
	return &cacheComponent{toolBase: toolBase{name: name}}
}

func (c *cacheComponent) Init() tea.Cmd { return nil }

func (c *cacheComponent) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case CallMsg:
		c.absorbRequests(msg.Call.Args)
		if requests, ok := ToolObjects(msg.Call.Args["requests"]); ok {
			for i, req := range requests {
				c.ensureEntries(i)
				c.entries[i].callBody = ToolString(req["key"])
			}
		} else {
			c.ensureEntries(0)
			c.entries[0].callBody = ToolString(msg.Call.Args["key"])
		}
	case ResponseMsg:
		resp := msg.Response.Response
		if results, ok := resultsOf(resp); ok {
			for i, result := range results {
				c.settle(i, result)
				c.entries[i].respBody = []string{ToolStatus(result, "key")}
			}
			return c, nil
		}
		c.settle(0, resp)
		c.ensureEntries(0)
		c.entries[0].respBody = []string{ToolStatus(resp, "key")}
	case ProgressMsg:
		if len(c.entries) > msg.Index {
			c.entries[msg.Index].progress = msg.Status
		}
	case InterruptMsg:
		c.interrupted = true
	}
	return c, nil
}

func (c *cacheComponent) View() tea.View { return tea.NewView(c.Render()) }

func (c *cacheComponent) Render() string {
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
			lines = append(lines, marker+" "+funcStyle.Render("\u2503"+e.name)+": "+e.callBody)
			continue
		}
		entry[0] = marker + " " + funcStyle.Render("\u2503"+e.name) + ": " + entry[0]
		lines = append(lines, strings.Join(entry, "\n"))
	}
	return strings.Join(lines, "\n") + "\n"
}

func (c *cacheComponent) marker(e *entry) string {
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

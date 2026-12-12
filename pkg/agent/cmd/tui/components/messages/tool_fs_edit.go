package messages

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// fsEditComponent renders file edits: path plus the +/- diff stats computed
// from the old/new text pairs.
type fsEditComponent struct {
	toolBase
}

func NewFsEditComponent() Tool {
	return &fsEditComponent{toolBase: toolBase{name: "fs_edit"}}
}

func (c *fsEditComponent) Init() tea.Cmd { return nil }

func (c *fsEditComponent) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case CallMsg:
		c.absorbRequests(msg.Call.Args)
		if requests, ok := ToolObjects(msg.Call.Args["requests"]); ok {
			for i, req := range requests {
				c.ensureEntries(i)
				c.entries[i].callBody = c.editCall(req)
			}
		} else {
			c.ensureEntries(0)
			c.entries[0].callBody = c.editCall(msg.Call.Args)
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

func (c *fsEditComponent) editCall(args map[string]any) string {
	edits, _ := ToolObjects(args["edits"])
	added, removed := toolEditStats(edits)
	return ToolString(args["path"]) + toolInfoStyle.Render(fmt.Sprintf(":+%d/-%d", added, removed))
}

func (c *fsEditComponent) View() tea.View { return tea.NewView(c.Render()) }

func (c *fsEditComponent) Render() string {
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
			body = append(body, strings.Split(strings.Join(e.respBody, "\n"), "\n")...)
		}
		if len(body) == 0 {
			lines = append(lines, marker+" "+funcStyle.Render("\u2503fs_edit")+": "+e.callBody)
			continue
		}
		body[0] = marker + " " + funcStyle.Render("\u2503fs_edit") + ": " + body[0]
		lines = append(lines, strings.Join(body, "\n"))
	}
	return strings.Join(lines, "\n") + "\n"
}

func (c *fsEditComponent) marker(e *entry) string {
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

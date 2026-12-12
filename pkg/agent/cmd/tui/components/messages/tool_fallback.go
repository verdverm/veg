package messages

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// toolComponent renders calls with no dedicated component: unknown names
// land here with raw JSON output and no call body.
type toolComponent struct {
	toolBase
}

func NewToolComponent(name string) Tool {
	return &toolComponent{toolBase: toolBase{name: name}}
}

func (c *toolComponent) Init() tea.Cmd { return nil }

func (c *toolComponent) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case CallMsg:
		c.absorbRequests(msg.Call.Args)
		c.ensureEntries(0)
	case ResponseMsg:
		resp := msg.Response.Response
		if results, ok := resultsOf(resp); ok {
			for i, result := range results {
				c.settle(i, result)
				c.entries[i].respBody = strings.Split(ToolJSON(result), "\n")
			}
			return c, nil
		}
		c.settle(0, resp)
		c.ensureEntries(0)
		c.entries[0].respBody = strings.Split(ToolJSON(resp), "\n")
	case ProgressMsg:
		if len(c.entries) > msg.Index {
			c.entries[msg.Index].progress = msg.Status
		}
	case InterruptMsg:
		c.interrupted = true
	}
	return c, nil
}

func (c *toolComponent) View() tea.View { return tea.NewView(c.Render()) }

func (c *toolComponent) Render() string {
	if len(c.entries) == 0 {
		c.ensureEntries(0)
	}
	var lines []string
	for _, e := range c.entries {
		marker := c.spinner()
		switch {
		case c.interrupted:
			marker = failureStyle.Render(IconBang)
		case e.settled && e.failed:
			marker = failureStyle.Render(IconCross)
		case e.settled:
			marker = IconCheck
		case e.progress != "":
			if s := strings.ToLower(e.progress); strings.Contains(s, "fail") || strings.Contains(s, "error") {
				marker = failureStyle.Render(IconCross)
			}
		}
		body := strings.TrimSpace(strings.Join(e.respBody, "\n"))
		if body == "" {
			lines = append(lines, marker+" "+funcStyle.Render("\u2503"+e.name))
			continue
		}
		lines = append(lines, marker+" "+funcStyle.Render("\u2503"+e.name)+": "+body)
	}
	return strings.Join(lines, "\n") + "\n"
}

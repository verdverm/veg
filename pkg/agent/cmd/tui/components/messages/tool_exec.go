package messages

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// execComponent renders shell command calls. The call body is the quoted
// script; each entry's response leads with its exit code and pairs
// stdout/stderr under explicit headers. The status rides in the leading
// marker slot instead of repeating in the body.
type execComponent struct {
	toolBase
}

func NewExecComponent() Tool {
	return &execComponent{toolBase: toolBase{name: "exec"}}
}

func (c *execComponent) Init() tea.Cmd { return nil }

func (c *execComponent) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case CallMsg:
		c.absorbRequests(msg.Call.Args)
		c.ensureEntries(0)
		if script := ToolString(msg.Call.Args["script"]); script != "" {
			c.entries[0].callBody = fmt.Sprintf("`%s`", script)
		}
	case ResponseMsg:
		resp := msg.Response.Response
		if results, ok := resultsOf(resp); ok {
			for i, result := range results {
				c.settle(i, result)
				c.entries[i].respBody = strings.Split(execBody(result), "\n")
			}
			return c, nil
		}
		c.settle(0, resp)
		c.ensureEntries(0)
		c.entries[0].respBody = strings.Split(execBody(resp), "\n")
	case ProgressMsg:
		if len(c.entries) > msg.Index {
			c.entries[msg.Index].progress = msg.Status
		}
	case InterruptMsg:
		c.interrupted = true
	}
	return c, nil
}

func execBody(resp map[string]any) string {
	body := fmt.Sprintf("%s\n--- stdout ---\n%s\n--- stderr ---\n%s\n--- end ---",
		ToolString(resp["exitCode"]),
		ToolString(resp["stdout"]), ToolString(resp["stderr"]))
	if errText := ToolString(resp["error"]); errText != "" {
		body += "\n" + errText
	}
	return body
}

func (c *execComponent) View() tea.View { return tea.NewView(c.Render()) }

func (c *execComponent) Render() string {
	if len(c.entries) == 0 {
		c.ensureEntries(0)
	}
	var lines []string
	for _, e := range c.entries {
		marker := c.spinner()
		switch {
		case c.interrupted:
			marker = failureStyle.Render(IconBang)
		case e.settled:
			if e.failed {
				marker = failureStyle.Render(IconCross)
			} else {
				marker = IconCheck
			}
		case e.progress != "":
			if s := strings.ToLower(e.progress); strings.Contains(s, "fail") || strings.Contains(s, "error") {
				marker = failureStyle.Render(IconCross)
			}
		}
		if c.toolVerbosity == ToolVerbosityCompact && e.settled {
			lines = append(lines, marker+" "+funcStyle.Render("\u2503exec"))
			continue
		}
		body := []string{}
		if e.callBody != "" {
			body = append(body, e.callBody)
		}
		if len(e.respBody) > 0 {
			if c.toolVerbosity == ToolVerbosityPreview {
				e.respBody = strings.Split(PreviewToolOutput(strings.Join(e.respBody, "\n")), "\n")
			}
			body = append(body, e.respBody...)
		}
		if len(body) == 0 {
			lines = append(lines, marker+" "+funcStyle.Render("\u2503exec"))
			continue
		}
		body[0] = marker + " " + funcStyle.Render("\u2503exec") + ": " + body[0]
		lines = append(lines, strings.Join(body, "\n"))
	}
	return strings.Join(lines, "\n") + "\n"
}

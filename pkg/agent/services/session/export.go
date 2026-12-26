package session

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"google.golang.org/adk/v2/session"
)

//go:embed export.md
var exportTemplate string

// Export renders a session transcript as markdown and writes it to
// <dir>/<session-id>.md, returning the output path.
func Export(sess session.Session, dir string) (string, error) {
	data := exportData{
		ID:         sess.ID(),
		AppName:    sess.AppName(),
		UserID:     sess.UserID(),
		LastUpdate: sess.LastUpdateTime().Local().Format("2006-01-02 15:04:05 MST"),
	}
	if t, err := sess.State().Get("title"); err == nil {
		if title, ok := t.(string); ok {
			data.Title = title
		}
	}
	if e, err := sess.State().Get("currEnv"); err == nil {
		if envURI, ok := e.(string); ok {
			data.CurrEnv = envURI
		}
	}

	currEnv := data.CurrEnv
	for evt := range sess.Events().All() {
		if env, ok := evt.Actions.StateDelta["currEnv"].(string); ok {
			currEnv = env
		}
		if evt.Content == nil {
			continue
		}
		entry := exportEntry{
			Author: evt.Author,
			Time:   evt.Timestamp.Local().Format("2006-01-02 15:04:05 MST"),
			Env:    currEnv,
		}
		for _, part := range evt.Content.Parts {
			if part == nil {
				continue
			}
			switch {
			case part.FunctionCall != nil:
				entry.ToolCalls = append(entry.ToolCalls, exportToolCall{
					Name: part.FunctionCall.Name,
					Args: formatExportArgs(part.FunctionCall.Args),
				})
			case part.FunctionResponse != nil:
				// omit tool output contents
			case part.Thought:
				entry.ThoughtLengths = append(entry.ThoughtLengths, len(part.Text))
			case part.Text != "":
				entry.Texts = append(entry.Texts, part.Text)
			}
		}
		if len(entry.Texts) > 0 || len(entry.ThoughtLengths) > 0 || len(entry.ToolCalls) > 0 {
			data.Entries = append(data.Entries, entry)
		}
	}

	tmpl, err := template.New("session-export").Parse(exportTemplate)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", err
	}

	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	outPath := filepath.Join(dir, sess.ID()+".md")
	if err := os.WriteFile(outPath, buf.Bytes(), 0644); err != nil {
		return "", err
	}
	return outPath, nil
}

type exportToolCall struct {
	Name string
	Args string
}

type exportEntry struct {
	Author         string
	Time           string
	Env            string
	Texts          []string
	ThoughtLengths []int
	ToolCalls      []exportToolCall
}

type exportData struct {
	ID         string
	AppName    string
	UserID     string
	Title      string
	LastUpdate string
	CurrEnv    string
	Entries    []exportEntry
}

// formatExportArgs renders tool arguments while omitting file/content payloads.
func formatExportArgs(args map[string]any) string {
	filtered := make(map[string]any, len(args))
	for k, v := range args {
		if k == "content" {
			if s, ok := v.(string); ok {
				filtered[k] = fmt.Sprintf("<%d chars>", len(s))
				continue
			}
			filtered[k] = "<omitted>"
			continue
		}
		filtered[k] = v
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(filtered)
	return strings.TrimSpace(buf.String())
}

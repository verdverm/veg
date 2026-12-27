package session

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	getStr := func(key string) string {
		if v, err := sess.State().Get(key); err == nil {
			s, _ := v.(string)
			return s
		}
		return ""
	}
	data.Agent = getStr("agent")
	data.Model = getStr("model")
	data.EnvName = getStr("envName")
	data.InitEnv, _ = sess.State().Get("initEnv")

	currEnv := data.CurrEnv
	seenUser := false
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
					ID:   part.FunctionCall.ID,
					Name: part.FunctionCall.Name,
					Args: part.FunctionCall.Args,
				})
			case part.FunctionResponse != nil:
				entry.ToolResults = append(entry.ToolResults, exportToolResult{
					ID:   part.FunctionResponse.ID,
					Name: part.FunctionResponse.Name,
					Data: part.FunctionResponse.Response,
				})
			case part.Thought:
				entry.ThoughtLengths = append(entry.ThoughtLengths, len(part.Text))
			case part.Text != "":
				entry.Texts = append(entry.Texts, part.Text)
			}
		}
		if len(entry.Texts) > 0 || len(entry.ThoughtLengths) > 0 || len(entry.ToolCalls) > 0 || len(entry.ToolResults) > 0 {
			if !seenUser && entry.Author == "user" {
				entry.ShowInit = true
				seenUser = true
			}
			data.Entries = append(data.Entries, entry)
		}
	}

	data.NoUser = !seenUser

	tmpl, err := template.New("session-export").Funcs(template.FuncMap{
		"json": func(v any) string {
			b, err := json.MarshalIndent(v, "", "  ")
			if err != nil {
				return fmt.Sprintf("%v", v)
			}
			return string(b)
		},
	}).Parse(exportTemplate)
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
	ID   string
	Name string
	Args map[string]any
}

type exportToolResult struct {
	ID   string
	Name string
	Data map[string]any
}

type exportEntry struct {
	Author         string
	Time           string
	Env            string
	ShowInit       bool
	Texts          []string
	ThoughtLengths []int
	ToolCalls      []exportToolCall
	ToolResults    []exportToolResult
}

type exportData struct {
	ID         string
	AppName    string
	UserID     string
	Title      string
	LastUpdate string
	CurrEnv    string
	Agent      string
	Model      string
	EnvName    string
	InitEnv    any
	NoUser     bool
	Entries    []exportEntry
}

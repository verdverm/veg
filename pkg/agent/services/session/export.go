package session

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/verdverm/veg/pkg/templates"
	"google.golang.org/adk/v2/session"
)

//go:embed templates
var exportTemplatesFS embed.FS

func parseExportTemplate(format string) (*templates.Template, error) {
	if format == "" {
		format = "default"
	}
	b, err := exportTemplatesFS.ReadFile("templates/" + format + "/" + format + ".md")
	if err != nil {
		return nil, fmt.Errorf("unknown export format %q: %w", format, err)
	}
	tmpl, err := templates.CreateFromString("session-export-"+format, string(b), templates.Delims{})
	if err != nil {
		return nil, err
	}
	tmpl.T = tmpl.T.Funcs(template.FuncMap{
		"ext": func(path string) string {
			return strings.TrimPrefix(filepath.Ext(path), ".")
		},
	})
	entries, err := exportTemplatesFS.ReadDir("templates/" + format)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || e.Name() == format+".md" || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		pb, err := exportTemplatesFS.ReadFile("templates/" + format + "/" + e.Name())
		if err != nil {
			return nil, err
		}
		name := strings.TrimSuffix(e.Name(), ".md")
		if _, err := tmpl.T.New(name).Parse(string(pb)); err != nil {
			return nil, err
		}
	}
	return tmpl, nil
}

// Export renders a session transcript in the given format (json or a template
// name) and writes it to <dir>/<session-id>/session-<format>.md (or session.json), returning the output path.
func Export(sess session.Session, dir string, format string) (string, error) {
	if format == "" {
		format = "default"
	}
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
	var calls []*exportToolCall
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
				tc := &exportToolCall{
					ID:   part.FunctionCall.ID,
					Name: part.FunctionCall.Name,
					Args: part.FunctionCall.Args,
				}
				entry.Items = append(entry.Items, exportItem{Tool: tc})
				calls = append(calls, tc)
			case part.FunctionResponse != nil:
				for _, tc := range calls {
					if tc.ID != "" && tc.ID == part.FunctionResponse.ID {
						tc.Response = part.FunctionResponse.Response
						break
					}
				}
			case part.Thought:
				entry.Items = append(entry.Items, exportItem{ThoughtLength: len(part.Text)})
			case part.Text != "":
				entry.Items = append(entry.Items, exportItem{Text: part.Text})
			}
		}
		if len(entry.Items) > 0 {
			if !seenUser && entry.Author == "user" {
				entry.ShowInit = true
				seenUser = true
			}
			data.Entries = append(data.Entries, entry)
		}
	}

	data.NoUser = !seenUser
	for ei := range data.Entries {
		for ii := range data.Entries[ei].Items {
			tc := data.Entries[ei].Items[ii].Tool
			if tc == nil {
				continue
			}
			for _, p := range PairToolBatch(tc.Args, tc.Response) {
				if len(p.Request) == 0 && p.Result == nil {
					continue
				}
				tc.Pairs = append(tc.Pairs, p)
			}
		}
	}

	outDir := filepath.Join(dir, sess.ID())
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return "", err
	}
	if format == "json" {
		out, err := json.MarshalIndent(data, "", "  ")
		if err != nil {
			return "", err
		}
		outPath := filepath.Join(outDir, "session.json")
		if err := os.WriteFile(outPath, out, 0644); err != nil {
			return "", err
		}
		return outPath, nil
	}

	tmpl, err := parseExportTemplate(format)
	if err != nil {
		return "", err
	}
	out, err := tmpl.Render(data)
	if err != nil {
		return "", err
	}
	outPath := filepath.Join(outDir, "session-"+format+".md")
	if err := os.WriteFile(outPath, out, 0644); err != nil {
		return "", err
	}
	return outPath, nil
}

type exportToolCall struct {
	ID       string
	Name     string
	Args     map[string]any
	Response map[string]any
	Pairs    []ToolPair
}

type exportItem struct {
	Text          string
	ThoughtLength int
	Tool          *exportToolCall
}

type exportEntry struct {
	Author   string
	Time     string
	Env      string
	ShowInit bool
	Items    []exportItem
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

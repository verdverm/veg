package session

import (
	"embed"
	_ "embed"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/verdverm/veg/pkg/templates"
	"google.golang.org/adk/v2/session"
)

//go:embed export.md
var exportTemplate string

//go:embed partials
var exportPartialsFS embed.FS

func parseExportTemplate() (*templates.Template, error) {
	tmpl, err := templates.CreateFromString("session-export", exportTemplate, templates.Delims{})
	if err != nil {
		return nil, err
	}
	tmpl.T = tmpl.T.Funcs(template.FuncMap{
		"ext": func(path string) string {
			return strings.TrimPrefix(filepath.Ext(path), ".")
		},
	})
	entries, err := exportPartialsFS.ReadDir("partials")
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		b, err := exportPartialsFS.ReadFile("partials/" + e.Name())
		if err != nil {
			return nil, err
		}
		name := strings.TrimSuffix(e.Name(), ".md")
		if _, err := tmpl.T.New(name).Parse(string(b)); err != nil {
			return nil, err
		}
	}
	return tmpl, nil
}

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
				tc := exportToolCall{
					ID:   part.FunctionCall.ID,
					Name: part.FunctionCall.Name,
					Args: part.FunctionCall.Args,
				}
				entry.ToolCalls = append(entry.ToolCalls, tc)
				calls = append(calls, &entry.ToolCalls[len(entry.ToolCalls)-1])
			case part.FunctionResponse != nil:
				for _, tc := range calls {
					if tc.ID != "" && tc.ID == part.FunctionResponse.ID {
						tc.Response = part.FunctionResponse.Response
						break
					}
				}
			case part.Thought:
				entry.ThoughtLengths = append(entry.ThoughtLengths, len(part.Text))
			case part.Text != "":
				entry.Texts = append(entry.Texts, part.Text)
			}
		}
		if len(entry.Texts) > 0 || len(entry.ThoughtLengths) > 0 || len(entry.ToolCalls) > 0 {
			if !seenUser && entry.Author == "user" {
				entry.ShowInit = true
				seenUser = true
			}
			data.Entries = append(data.Entries, entry)
		}
	}

	data.NoUser = !seenUser
	for ei := range data.Entries {
		for ci := range data.Entries[ei].ToolCalls {
			tc := &data.Entries[ei].ToolCalls[ci]
			for _, p := range PairToolBatch(tc.Args, tc.Response) {
				if len(p.Request) == 0 && p.Result == nil {
					continue
				}
				tc.Pairs = append(tc.Pairs, p)
			}
		}
	}

	tmpl, err := parseExportTemplate()
	if err != nil {
		return "", err
	}
	out, err := tmpl.Render(data)
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	outPath := filepath.Join(dir, sess.ID()+".md")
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

type exportEntry struct {
	Author         string
	Time           string
	Env            string
	ShowInit       bool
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
	Agent      string
	Model      string
	EnvName    string
	InitEnv    any
	NoUser     bool
	Entries    []exportEntry
}

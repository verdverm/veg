package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/common"
	"github.com/verdverm/veg/pkg/consts"
	"github.com/verdverm/veg/pkg/cuetils"
)

const sessionExportTemplate = `# Session {{ .ID }}
{{- if .Title }}

**Title:** {{ .Title }}
{{- end }}

- App: {{ .AppName }}
- User: {{ .UserID }}
- Last Update: {{ .LastUpdate }}

{{ range .Entries -}}
## {{ .Author }} ({{ .Time }})

{{ range .Texts }}{{ . }}

{{ end -}}
{{ range .ThoughtLengths }}*[thinking: {{ . }} chars]*

{{ end -}}
{{ range .ToolCalls }}- **{{ .Name }}**: ` + "`" + `{{ .Args }}` + "`" + `
{{ end }}
{{ end }}`

type sessionExportToolCall struct {
	Name string
	Args string
}

type sessionExportEntry struct {
	Author         string
	Time           string
	Texts          []string
	ThoughtLengths []int
	ToolCalls      []sessionExportToolCall
}

type sessionExportData struct {
	ID         string
	AppName    string
	UserID     string
	Title      string
	LastUpdate string
	Entries    []sessionExportEntry
}

func SessionExport(args []string, rflags flags.RootPflagpole, aflags flags.AgentPflagpole) error {
	args, _ = cuetils.PercentSplitArgs(args)
	if len(args) != 1 {
		return fmt.Errorf("usage: veg agent session export <sid>")
	}
	sid := args[0]

	R, AR, _, err := commonStart(nil, rflags, aflags)
	if err != nil && !errors.Is(err, ErrNoMatches) {
		return err
	}

	sess, err := common.SessionGet(R.Ctx, AR, consts.VEG_DEFAULT_USER, sid)
	if err != nil {
		return err
	}

	data := sessionExportData{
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

	for evt := range sess.Events().All() {
		if evt.Content == nil {
			continue
		}
		entry := sessionExportEntry{
			Author: evt.Author,
			Time:   evt.Timestamp.Local().Format("2006-01-02 15:04:05 MST"),
		}
		for _, part := range evt.Content.Parts {
			if part == nil {
				continue
			}
			switch {
			case part.FunctionCall != nil:
				entry.ToolCalls = append(entry.ToolCalls, sessionExportToolCall{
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

	tmpl, err := template.New("session-export").Parse(sessionExportTemplate)
	if err != nil {
		return err
	}

	dir := filepath.Join(".sessions", "veg")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	outPath := filepath.Join(dir, sid+".md")
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()

	if err := tmpl.Execute(f, data); err != nil {
		return err
	}
	fmt.Println(outPath)
	return nil
}

// formatExportArgs renders tool arguments while omitting file/content payloads.
func formatExportArgs(args map[string]any) string {
	filtered := make(map[string]any, len(args))
	for k, v := range args {
		if k == "content" {
			if s, ok := v.(string); ok {
				filtered[k] = fmt.Sprintf("<%s chars>", fmt.Sprint(len(s)))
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

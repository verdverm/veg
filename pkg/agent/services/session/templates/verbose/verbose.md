# Session {{ .ID }}
{{- if .Title }}

**Title:** {{ .Title }}
{{- end }}

- App: {{ .AppName }}
- User: {{ .UserID }}
- Last Update: {{ .LastUpdate }}
{{- if .CurrEnv }}
- Env: {{ .CurrEnv }}
{{- end }}

{{ define "initEnv" -}}
### Initial Environment

{{- if .Agent }}
- Agent: {{ .Agent }}
{{- end }}
{{- if .Model }}
- Model: {{ .Model }}
{{- end }}
{{- if .EnvName }}
- Env Name: {{ .EnvName }}
{{- end }}
{{- if .InitEnv }}

```json
{{ json .InitEnv }}
```
{{- end }}
{{ end }}

{{ if .NoUser }}{{ template "initEnv" . }}{{ end }}
{{ range .Entries -}}
{{ if .ShowInit }}{{ template "initEnv" $ }}
{{ end -}}
## {{ .Author }} ({{ .Time }}){{ if .Env }} [{{ .Env }}]{{ end }}

{{ range .Texts }}{{ . }}

{{ end -}}
{{ range .ThoughtLengths }}*[thinking: {{ . }} chars]*

{{ end -}}
{{ range .ToolCalls -}}
### {{ .Name }}

```json
{{ json .Args }}
```

{{ range .Pairs -}}
{{ if .Result }}
```json
{{ json .Result }}
```
{{ end -}}
{{ end }}
{{ end -}}
{{ end }}
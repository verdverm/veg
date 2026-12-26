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

{{ range .Entries -}}
## {{ .Author }} ({{ .Time }}){{ if .Env }} [{{ .Env }}]{{ end }}

{{ range .Texts }}{{ . }}

{{ end -}}
{{ range .ThoughtLengths }}*[thinking: {{ . }} chars]*

{{ end -}}
{{ range .ToolCalls }}- **{{ .Name }}**: `{{ .Args }}`
{{ end }}
{{ end }}
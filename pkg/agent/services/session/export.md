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

{{- $a := .Args }}
{{ if eq .Name "fs_read" -}}
- path: `{{ $a.path }}`
{{- if $a.startLine }}
- startLine: `{{ $a.startLine }}`
{{- end }}
{{- if $a.endLine }}
- endLine: `{{ $a.endLine }}`
{{- end }}
{{- else -}}

```json
{{ json $a }}
```
{{- end }}

{{ end }}
{{ range .ToolResults -}}
{{ if ne .Name "fs_read" -}}
### {{ .Name }} result

```json
{{ json .Data }}
```
{{ end }}
{{ end }}
{{ end }}
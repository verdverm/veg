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

{{ range .Items -}}
{{ if .Tool }}{{ $t := .Tool }}
{{ if eq $t.Name "fs_read" }}{{ template "fs_read" $t }}
{{ else if eq $t.Name "fs_write" }}{{ template "fs_write" $t }}
{{ else if eq $t.Name "fs_edit" }}{{ template "fs_edit" $t }}
{{ else if eq $t.Name "exec" }}{{ template "exec" $t }}
{{ else }}{{ template "toolDefault" $t }}
{{ end -}}
{{ else if gt .ThoughtLength 0 }}*[thinking: {{ .ThoughtLength }} chars]*

{{ else }}{{ .Text }}

{{ end -}}
{{ end -}}
{{ end }}
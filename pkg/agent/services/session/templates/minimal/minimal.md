# Session {{ .ID }}

{{ range .Entries -}}
## {{ .Author }}

{{ range .Items }}{{ if .Text }}{{ .Text }}

{{ end }}{{ end -}}
{{ end }}
{{ range .Pairs }}
### fs_read

- path: `{{ .Request.path }}`
{{- if .Request.startLine }}
- startLine: `{{ .Request.startLine }}`
{{- end }}
{{- if .Request.endLine }}
- endLine: `{{ .Request.endLine }}`
{{- end }}
{{ end }}

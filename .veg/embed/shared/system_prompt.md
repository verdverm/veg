{{- range .promptSections }}
{{ trimspace . }}

{{ end -}}
{{- range .rootInstructions }}
## Project instructions: {{ .Path }}

{{ trimspace .Content }}

{{ end -}}

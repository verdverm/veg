{{ range .Pairs }}
### fs_edit

`{{ .Request.path }}` — {{ .Result.status }}

{{ range .Request.edits }}
- **old**:

```text
{{ .old }}
```

- **new**:

```text
{{ .new }}
```
{{ end }}
{{ end }}

{{ range .Pairs }}
### fs_write

`{{ .Request.path }}` — {{ .Result.status }}

```{{ ext .Request.path }}
{{ .Request.content }}
```
{{ end }}

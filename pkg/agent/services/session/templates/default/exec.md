{{ range .Pairs }}
### exec (exit {{ .Result.exitCode }})

```sh
{{ .Request.script }}
```

```text
{{ .Result.stdout }}
```
{{ end }}

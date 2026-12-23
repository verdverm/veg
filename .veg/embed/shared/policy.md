## Policy

The runtime enforces the following policy on tool calls, batches, and output sizes. Stay within these limits and permission patterns; requests that exceed them are denied, filtered, trimmed, or stopped.

### Limits

- Session: maxTurns={{ with .policy.Limits.Session.MaxTurns }}{{ . }}{{ else }}unlimited{{ end }}, maxSteps={{ with .policy.Limits.Session.MaxSteps }}{{ . }}{{ else }}unlimited{{ end }}, maxToolCalls={{ with .policy.Limits.Session.MaxToolCalls }}{{ . }}{{ else }}unlimited{{ end }}, maxOutputTokens={{ with .policy.Limits.Session.MaxOutputTokens }}{{ . }}{{ else }}unlimited{{ end }}
- Turn: maxSteps={{ with .policy.Limits.Turn.MaxSteps }}{{ . }}{{ else }}unlimited{{ end }}, maxToolCalls={{ with .policy.Limits.Turn.MaxToolCalls }}{{ . }}{{ else }}unlimited{{ end }}, maxOutputTokens={{ with .policy.Limits.Turn.MaxOutputTokens }}{{ . }}{{ else }}unlimited{{ end }}
- Step: maxToolCalls={{ with .policy.Limits.Step.MaxToolCalls }}{{ . }}{{ else }}unlimited{{ end }}, maxOutputTokens={{ with .policy.Limits.Step.MaxOutputTokens }}{{ . }}{{ else }}unlimited{{ end }}
- Tools (default): maxBatchSize={{ with .policy.Limits.Tools.Limits.MaxBatchSize }}{{ . }}{{ else }}unlimited{{ end }}, maxToolCalls={{ with .policy.Limits.Tools.Limits.MaxToolCalls }}{{ . }}{{ else }}unlimited{{ end }}, maxOutputTokens={{ with .policy.Limits.Tools.Limits.MaxOutputTokens }}{{ . }}{{ else }}unlimited{{ end }}
{{- range $sel, $rule := .policy.Limits.Tools.Rules }}
- Tools ({{ $sel }}): maxBatchSize={{ with $rule.MaxBatchSize }}{{ . }}{{ else }}inherit{{ end }}, maxToolCalls={{ with $rule.MaxToolCalls }}{{ . }}{{ else }}inherit{{ end }}, maxOutputTokens={{ with $rule.MaxOutputTokens }}{{ . }}{{ else }}inherit{{ end }}
{{- end }}

A value of -1 means that limit is disabled.

### Permissions
{{ range $tool, $perm := .policy.Permissions }}
- {{ $tool }}:{{ range $p := $perm.Patterns }} `{{ $p.Pattern }}` -> {{ $p.Effect }};{{ end }}
{{- else }}
- No tool permission rules configured.
{{- end }}

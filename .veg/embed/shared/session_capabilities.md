## Session capabilities

Tool results are returned directly in tool history. Veg tools accept a list of typed requests and return one corresponding result per request. Consult each tool's schema for request fields, limits, and errors.

{{- with .agent.Tools }}
Tools: {{ join ", " . }}
{{- end }}
{{- with .agent.Toolsets }}
Toolsets: {{ join ", " . }}
{{- end }}
{{- with .agent.Mcp }}
MCP: {{ join ", " . }}
{{- end }}
{{- with .agent.SubAgents }}
Subagents: {{ join ", " . }}
{{- end }}

# veg — Wiki Setup

## Requirements

- **Typesense** — must be reachable, default `http://localhost:8108`. Managed by veg's service
  infrastructure, or externally provided; either is supported.
- **An embedding endpoint** for vector search — OpenAI-compatible, served by vLLM, Ollama,
  OpenAI, or similar. Full-text search works without it.
- Credential environment variables keep their provider-standard names (`EXA_API_KEY`,
  `TAVILY_API_KEY`, `SEARXNG_BASE_URL`). veg-owned variables use the `VEG_` prefix.

## Quick Start

### 1. Install

```sh
go install github.com/verdverm/veg/cmd/veg@latest
veg version
```

### 2. Start Typesense

**Option A — managed:** veg's service/container infrastructure starts and owns the Typesense
container. Image, version, ports, credentials, volumes, and managed-vs-external policy live in the
service configuration.

**Option B — external:** point veg at a Typesense you already run — local Docker, Kubernetes, or
Typesense Cloud. veg does not start a container for an externally managed endpoint.

```sh
veg doctor          # reports Typesense connectivity, schema, and chunk counts
```

### 3. Configure

Project configuration is `.veg/gmd.cue`, loaded by veg's existing CUE runtime. `veg wiki init`
creates it and, optionally, the requested source directories.

```cue
package config

// one source model: ordinary sources and wikis are configurations of the same subsystem
Wiki: {
  sources: mydocs: {
    path:     "docs"
    patterns: ["**/*.md"]
    ignore:   ["node_modules/**"]
    context:  "MyApp user documentation"
  }
}
```

`.veg/{shadow,dm,data}` are reserved paths and stay reserved. Typesense remains authoritative for
index data; searchable content is never stored in veg's database.

### 4. Index and search

```sh
veg wiki update             # scan, chunk, embed, index
veg wiki status             # verify docs are indexed
veg wiki search "your terms"
```

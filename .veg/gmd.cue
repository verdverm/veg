package config

import webschema "github.com/verdverm/veg/schemas/web"

// Project configuration, ported from gmd's .gmd/config.cue.

collections: docs: {
	context:  "Project documentation"
	path:     "docs"
	patterns: ["**/*.md"]
	ignore: [
		"working/**",
	]

	// Optional: define frontmatter fields to index for faceted search/filtering.
	// Fields must match YAML frontmatter keys in your markdown files.
	// Supported types: string, string[], int32, float, bool
	// fields: {
	// 	tags:  { type: "string[]", facet: true }
	// 	author: { type: "string", facet: true }
	// 	rating: { type: "float", sort: true }
	// }
}

collections: agentsmd: {
	context:  "Project AGENTS.md"
	path:     "."
	patterns: ["**/AGENTS.md"]
	ignore: [
		".extern/**",
		".veg/**",
		"pkg/agentsmd/content/**",
		"pkg/wiki/skills/**",
	]
}

// Web search/fetch/crawl provider configuration.
web: webschema.#Web

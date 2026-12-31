package gen

import (
	"github.com/verdverm/veg/schemas"
	"github.com/verdverm/veg/schemas/common"
	"github.com/verdverm/veg/schemas/create"
)

// Definition for a generator
Generator: {
	schemas.Veg
	#veg: gen: root: true

	// Base directory for the output
	Outdir: string | *"./"

	// Name of the generator, will default to kebab(label) where defined
	Name: common.NameLabel

	// Generator wide input value to templates.
	// Merged with any template or file level In values
	//   File.In will extend or replace any top-level fields here
	In: {...}

	// Should In be added to the input of every output file?
	applyInToAllOut: bool | *true

	// doing this in the schema crushes CUE performance
	//if applyInToAllOut == true {
	//  Out: [...{"In": In}]
	//}

	// TODO, Generator wide cue.Value for writing incomplete values
	Val: _

	// Enable Diff3
	Diff3: bool | *true

	// Formatting Control
	Formatting: {
		// default for all files, unless overridden in a file
		Disabled: bool | *false

		// Should data files also be formatted?
		// (cue,yaml,json,toml,xml)
		FormatData: bool | *true

		// Map of names to formatter config values.
		//   Supports multiple configurations for a formatter,
		//   particularly useful for prettier.
		// Veg has defaults it will use if none are specified

		// map from file extensions to formatters
		Formatters: [string]~(Extension,_): {
			// Name of the formatter, like 'prettier' or 'black'
			Formatter: string
			// formatter specific configuration
			Config: _
		}
	}

	PreFlow?:  _ // run veg flow beforehand
	PostFlow?: _ // run veg flow afterwards

	// The final list of files for veg to generate
	Out: [...File]

	// Embedded content loaded via CUE @embed into strings.
	EmbeddedTemplates: [string]~(name,_): Template
	EmbeddedPartials: [string]~(name,_):  Template
	EmbeddedStatics: [string]~(name,_):   string

	// For subgenerators so a generator can leverage and design for other vegmods
	Generators: [string]~(name,_): Generator & {Name: name}

	// Embed the creator to get creator fields
	create.Creator

	// print debug info during load & gen
	Debug: bool | *false

	// TODO, consider adding 'Override*' for templates, partials, statics

	// Note, open so you can have any extra fields
	...
}

// deprecated
#Generator:    Generator
#VegGenerator: Generator

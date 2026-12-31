@extern(embed)
package creators

import (
	"github.com/verdverm/veg/schemas/common"
	"github.com/verdverm/veg/schemas/gen"
)

_cliFiles: _ @embed(glob="templates/.veg/cli.cue",type=text)

Creator: gen.Generator & {
	@gen(creator)

	Create: {
		Message: {
			let name = Input.name
			Before: "Creating a new Go Cli"
			After: """
				Your new Cli generator is ready, run the following
				to generate the code, build the binary, and run \(name).

				now run 'make first'    (cd to the --outdir if used)
				"""
		}

		Args: [...string]
		if len(Args) > 0 {
			Input: name: Args[0]
		}

		Input: {
			name:      string
			repo:      string
			about:     string
			releases:  bool | *false
			updates:   bool | *false
			telemetry: bool | *false
		}

		Prompt: [{
			Name:       "name"
			Type:       "input"
			Prompt:     "What is your CLI named"
			Required:   true
			Validation: common.NameLabel
		}, {
			Name:       "repo"
			Type:       "input"
			Prompt:     "Git repository"
			Default:    "github.com/user/repo"
			Validation: common.NameLabel
		}, {
			Name:       "about"
			Type:       "input"
			Prompt:     "Tell us a bit about it..."
			Required:   true
			Validation: common.NameLabel
		}, {
			Name:    "releases"
			Type:    "confirm"
			Prompt:  "Enable GoReleaser tooling"
			Default: true
		},

			if Input.releases == true {
				Name:    "updates"
				Type:    "confirm"
				Prompt:  "Enable self updating"
				Default: true
			},

			if Input.releases == true {
				Name:   "telemetry"
				Type:   "confirm"
				Prompt: "Enable telemetry"
			},
		]
	}

	In: {
		Create.Input
		...
	}

	Out: [...gen.File] & [
		{TemplatePath: ".veg/cli.cue", Filepath: ".veg/cli.cue"},
		{TemplatePath: "cue.mod/module.cue", Filepath: "cue.mod/module.cue"},
	]

	EmbeddedTemplates: {
		".veg/cli.cue": {Content: _cliFiles["templates/.veg/cli.cue"]}
		"debug.yaml":   {Content: "{{ yaml . }}"}
		"cue.mod/module.cue": {
			Content: """
				module: "{{ .repo }}"
				"cue":  "0.6.0"

				require: {
					"github.com/verdverm/vegmod-cli": "v0.8.9"
					"github.com/verdverm/veg":        "v0.6.8"
				}
				"""
		}
	}
}

@extern(embed)
package gen

_templates: _ @embed(glob="templates/*",type=text)
_partials:  _ @embed(glob="partials/*",type=text)

Generator: {
	EmbeddedTemplates: {
		"go.mod":         {Content: _templates["templates/go.mod"]}
		"main.go":        {Content: _templates["templates/main.go"]}
		"root.go":        {Content: _templates["templates/root.go"]}
		"flags.go":       {Content: _templates["templates/flags.go"]}
		"version.go":     {Content: _templates["templates/version.go"]}
		"verinfo.go":     {Content: _templates["templates/verinfo.go"]}
		"update.go":      {Content: _templates["templates/update.go"]}
		"completions.go": {Content: _templates["templates/completions.go"]}
		"cmd.go":         {Content: _templates["templates/cmd.go"]}
	}
	EmbeddedPartials: {
		"args-parse.go":     {Content: _partials["partials/args-parse.go"]}
		"flag-init.go":      {Content: _partials["partials/flag-init.go"]}
		"go-helpers.go":     {Content: _partials["partials/go-helpers.go"]}
		"go.mod":            {Content: _partials["partials/go.mod"]}
		"lib-args.go":       {Content: _partials["partials/lib-args.go"]}
		"lib-call.go":       {Content: _partials["partials/lib-call.go"]}
		"pflag-init.go":     {Content: _partials["partials/pflag-init.go"]}
		"test-cli-args.txt": {Content: _partials["partials/test-cli-args.txt"]}
	}
}

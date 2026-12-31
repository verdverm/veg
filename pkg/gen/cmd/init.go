package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"cuelang.org/go/cue"

	"github.com/verdverm/veg/cmd/veg/flags"
	hfmt "github.com/verdverm/veg/pkg/fmt"
	"github.com/verdverm/veg/pkg/runtime"
	"github.com/verdverm/veg/pkg/templates"
	"github.com/verdverm/veg/pkg/verinfo"
	"github.com/verdverm/veg/pkg/yagu"
)

func InitModule(name string, rootflags flags.RootPflagpole, cmdflags flags.GenFlagpole) error {
	module := "veg.io"
	if strings.Contains(name, "/") {
		i := strings.LastIndex(name, "/")
		module, name = name[:i], name[i+1:]
	}
	// possibly extract explicit package
	pkg := name
	if strings.Contains(name, ":") {
		i := strings.LastIndex(name, ":")
		name, pkg = name[:i], name[i+1:]
	}
	fmt.Printf("Initializing: %s/%s in pkg %s\n", module, name, pkg)

	ver := verinfo.VegVersion
	if !strings.HasPrefix(ver, "v") {
		ver = "v" + ver
	}

	// construct template input data
	data := map[string]interface{}{
		"CueVer":       verinfo.CueVersion,
		"VegSchemaVer": verinfo.VegSchemaVersion,
		"VegVer":       ver,
		"Module":       module,
		"Name":         name,
		"Package":      pkg,
	}

	// local helper to render and write embedded templates
	render := func(outpath, content string) error {
		if rootflags.Verbosity > 0 {
			fmt.Println("rendering:", outpath)
		}
		ft, err := templates.CreateFromString(outpath, content, templates.Delims{})
		if err != nil {
			return err
		}
		bs, err := ft.Render(data)
		if err != nil {
			return err
		}
		if outpath == "-" {
			fmt.Println(string(bs))
			return nil
		} else {
			bs, err = hfmt.FormatSource(outpath, bs, "", nil, true)
			// only want real errors
			// todo, we may want to inform the user better here
			if err != nil {
				if _, ok := err.(*hfmt.NoFormatterError); !ok {
					return err
				}
			}
			if strings.Contains(outpath, "/") {
				dir, _ := filepath.Split(outpath)
				err := os.MkdirAll(dir, 0755)
				if err != nil {
					return err
				}
			}
			return os.WriteFile(outpath, bs, 0644)
		}
	}

	err := render(name+".cue", newModuleTopTemplate)
	if err != nil {
		return err
	}
	err = render("gen/gen.cue", newModuleGenTemplate)
	if err != nil {
		return err
	}
	err = render("cue.mod/module.cue", cuemodFileTemplate)
	if err != nil {
		return err
	}
	// fetch deps with the currently running executable
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	out, err := exec.Command(executable, "mod", "tidy").CombinedOutput()
	fmt.Println(string(out))
	if err != nil {
		return err
	}
	// make some dirs
	dirs := []string{"templates", "partials", "statics", "examples", "creators", "gen", "schema"}
	for _, dir := range dirs {
		err = os.MkdirAll(dir, 0755)
		if err != nil {
			return err
		}
	}

	err = render("-", finalMsg)
	if err != nil {
		return err
	}

	return nil
}

func adhocAsModule(R *runtime.Runtime, aopts AdhocOptions) error {
	name := aopts.AsModule
	module := "veg.io"
	if strings.Contains(name, "/") {
		i := strings.LastIndex(name, "/")
		module, name = name[:i], name[i+1:]
	}
	// possibly extract explicit package
	pkg := name
	if strings.Contains(name, ":") {
		i := strings.LastIndex(name, ":")
		name, pkg = name[:i], name[i+1:]
	}
	fmt.Printf("Initializing: %s/%s in pkg %s\n", module, name, pkg)

	// parse template flags
	tcfgs := []AdhocTemplateConfig{}
	tfiles := make([]string, 0)
	copies := map[string]string{}
	copyEmbedded := func(source, dir string) (string, error) {
		basename := filepath.Base(source)
		destination := filepath.Join(dir, basename)
		if previous, ok := copies[destination]; ok && previous != source {
			return "", fmt.Errorf("cannot scaffold both %q and %q as %q", previous, source, destination)
		}
		copies[destination] = source
		return destination, nil
	}
	for _, tf := range aopts.Template {
		cfg, err := ParseTemplateFlag(tf)
		if err != nil {
			return err
		}
		paths := []string{cfg.Filepath}
		if strings.Contains(cfg.Filepath, "*") {
			paths, err = yagu.FilepathsFromGlobs(paths)
			if err != nil {
				return err
			}
		}
		for _, path := range paths {
			mapped := cfg
			if path != "" {
				mapped.Filepath, err = copyEmbedded(path, "templates")
				if err != nil {
					return err
				}
				tfiles = append(tfiles, mapped.Filepath)
			}
			tcfgs = append(tcfgs, mapped)
		}
	}
	partials := []string{}
	for _, partial := range aopts.Partial {
		paths, err := yagu.FilepathsFromGlobs([]string{partial})
		if err != nil {
			return err
		}
		if len(paths) == 0 {
			return fmt.Errorf("adhoc partial %q matched no files", partial)
		}
		for _, path := range paths {
			destination, err := copyEmbedded(path, "partials")
			if err != nil {
				return err
			}
			partials = append(partials, destination)
		}
	}

	// top-level fields that would have been accessible
	ins := []string{}

	// the function that decides if a top-level field
	// should be added to the generator templates
	// this is necessary so that the refrenced inputs still work
	keep := func(value cue.Value) bool {
		path := value.Path().String()
		for _, node := range R.Nodes {
			// if we find a match, we need to decide
			if path == node.Veg.Path {
				// exceptions to the rule below
				// - it is a datamodel
				if node.Veg.Datamodel.Root {
					return true
				}

				// don't keep anything with a $veg field
				return false
			}
		}
		return true
	}

	// get top-level CUE value as a struct
	S, err := R.Value.Struct()
	if err != nil {
		return err
	}

	// Loop through all top level fields
	// They must be regular by design
	iter := S.Fields()
	for iter.Next() {
		if keep(iter.Value()) {
			ins = append(ins, iter.Label())
		}
	}

	ver := verinfo.VegVersion
	if !strings.HasPrefix(ver, "v") {
		ver = "v" + ver
	}

	// construct template input data
	data := map[string]interface{}{
		"Configs":      tcfgs,
		"CueVer":       verinfo.CueVersion,
		"Entrypoints":  R.Entrypoints,
		"VegSchemaVer": verinfo.VegSchemaVersion,
		"VegVer":       ver,
		"Inputs":       ins,
		"Module":       module,
		"Name":         name,
		"Outdir":       aopts.Outdir,
		"Package":      pkg,
		"Partials":     partials,
		"Templates":    tfiles,
	}

	// local helper to render and write embedded templates
	render := func(outpath, content string) error {
		if R.Flags.Verbosity > 0 {
			fmt.Println("rendering:", outpath)
		}
		ft, err := templates.CreateFromString(outpath, content, templates.Delims{})
		if err != nil {
			return err
		}
		bs, err := ft.Render(data)
		if err != nil {
			return err
		}
		if outpath == "-" {
			fmt.Println(string(bs))
			return nil
		} else {
			bs, err = hfmt.FormatSource(outpath, bs, "", nil, true)
			if err != nil {
				// only want real errors
				// todo, we may want to inform the user better here
				if err != nil {
					if _, ok := err.(*hfmt.NoFormatterError); !ok {
						return err
					}
				}
			}

			if strings.Contains(outpath, "/") {
				dir, _ := filepath.Split(outpath)
				err := os.MkdirAll(dir, 0755)
				if err != nil {
					return err
				}
			}
			return os.WriteFile(outpath, bs, 0644)
		}
	}

	if R.Flags.Verbosity > 0 {
		fmt.Println("writing:", name)
	}
	if name == "-" {
		err = render(name, asModuleTopTemplate)
		if err != nil {
			return err
		}
		err = render(name, asModuleGenTemplate)
		if err != nil {
			return err
		}
		err = render(name, asModuleEmbedTemplate)
		if err != nil {
			return err
		}
	} else {
		err = render(name+".cue", asModuleTopTemplate)
		if err != nil {
			return err
		}
		err = render("gen/gen.cue", asModuleGenTemplate)
		if err != nil {
			return err
		}
		err = render("gen/embed.cue", asModuleEmbedTemplate)
		if err != nil {
			return err
		}
		err = render("cue.mod/module.cue", cuemodFileTemplate)
		if err != nil {
			return err
		}

		for destination, source := range copies {
			bs, err := os.ReadFile(source)
			if err != nil {
				return fmt.Errorf("while reading adhoc scaffold input %q: %w", source, err)
			}
			if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
				return err
			}
			if err := os.WriteFile(destination, bs, 0644); err != nil {
				return err
			}
		}

		// fetch deps with the currently running executable
		executable, err := os.Executable()
		if err != nil {
			return err
		}
		cmd := exec.Command(executable, "mod", "tidy")
		out, err := cmd.CombinedOutput()
		fmt.Println(string(out))
		if err != nil {
			return err
		}

		err = render("-", finalMsg)
		if err != nil {
			return err
		}
	}

	return nil
}

const asModuleTopTemplate = `
package {{ snake .Package }}

import (
	"{{ .Module }}/{{ .Name }}/gen"
)

// these are local labels that will align with the data file
{{- range .Inputs }}
{{.}}: _
{{- end }}


// This is example usage of your generator
{{ camelT .Name }}: gen.Generator & {
	@gen({{ .Name }})

	// inputs to the generator
	{{ range .Inputs -}}
	"{{.}}": {{.}},
	{{ else }}
	// you almost certainly need to
	// manually add input data here
	// Data: data
	{{- end }}

	// other settings
	{{ if .Outdir }}
	Outdir: "{{ .Outdir }}"
	{{ end }}
}
`

const asModuleGenTemplate = `
package gen

import (
	"github.com/verdverm/veg/schemas/gen"
)

// This is your reusable generator module
Generator: gen.Generator & {

	//
	// user input fields
	//

	// this is the interface for this generator module
	// typically you enforce schema(s) here
	{{ range .Inputs -}}
	{{.}}: _
	{{ else }}
	// you almost certainly need to
	// manually add input fields & schemas here
	// Data: _
	// Input: #Input
	{{- end }}

	//
	// Internal Fields
	//

	// This is the global input data the templates will see
	// You can reshape and transform the user inputs
	// While we put it under internal, you can expose In
	In: {
		// if you want to user your input data
		// add top-level fields from your
		// CUE entrypoints here, adjusting as needed
		// Since you made this a module for others,
		// it won't output until this field is filled

		{{ range .Inputs -}}
		"{{.}}": {{ . }}
		{{ else }}
		// you almost certainly need to
		// manually add input fields & schemas here
		// "data": _
		// "input": #Input
		{{- end }}

		...
	}

	// Templates and partials are copied into this module and loaded with CUE @embed.
	{{ if .Templates }}EmbeddedTemplates: {
		{{ range .Templates }}"{{ . }}": {Content: _templates["{{ . }}"]}
		{{ end }}
	}{{ else }}EmbeddedTemplates: {}
	{{ end }}
	{{ if .Partials }}EmbeddedPartials: {
		{{ range .Partials }}"{{ . }}": {Content: _partials["{{ . }}"]}
		{{ end }}
	}{{ else }}EmbeddedPartials: {}
	{{ end }}
	EmbeddedStatics: {}

	// The final list of files for veg to generate
	Out: [...gen.#File] & [
		{{ range $i, $cfg := .Configs -}}
		{{ if $cfg.Repeated }}for _, t in t_{{ $i }} { t }{{ else }}t_{{ $i }}{{end}},
		{{ end }}
	]

	// These are the -T mappings
	{{ range $i, $cfg := .Configs -}}
	{{ if $cfg.Repeated }}	t_{{ $i }}: [ for _, el in In.{{ $cfg.Cuepath }} {
		{{ if $cfg.DataFormat }}Val: el
		DatafileFormat: "{{ $cfg.DataFormat }}"
		{{ else }}In: el
		TemplatePath: "{{ $cfg.Filepath }}"
		{{ end }}Filepath: "{{ $cfg.Outpath }}"
	}]
	{{ else }}	t_{{ $i }}: {
		{{ if $cfg.DataFormat }}Val: {{ if $cfg.Cuepath }}In.{{ $cfg.Cuepath }}{{ else }}In{{ end }}
		DatafileFormat: "{{ $cfg.DataFormat }}"
		{{ else }}{{ if $cfg.Cuepath }}In: In.{{ $cfg.Cuepath }}{{ end }}
		{{ if $cfg.Schema }}In: {{ $cfg.Schema }}{{ end }}
		TemplatePath: "{{ $cfg.Filepath }}"
		{{ end }}Filepath: "{{ $cfg.Outpath }}"
	}
	{{ end }}
	{{ end }}

	// so your users can build on this
	...
}
`

const asModuleEmbedTemplate = `@extern(embed)
package gen

_templates: _ @embed(glob="templates/*",type=text)
_partials:  _ @embed(glob="partials/*",type=text)
`

const initMsg = `To run the '{{.Name}}' generator...
  $ veg gen        ... or ...
  $ veg gen{{range .Entrypoints}} {{.}}{{ end }} {{ .Name }}.cue -G {{ .Name }}
`
const newModuleTopTemplate = `
package {{ snake .Package }}

import (
	"{{ .Module }}/{{ .Name }}/gen"
)

// This is example usage of your generator
{{ camelT .Name }}: gen.Generator & {
	@gen({{ .Name }})

	// inputs to the generator
	Data: { ... }
	Outdir: "./out/"
}
`

const newModuleGenTemplate = `
package gen

import (
	"github.com/verdverm/veg/schemas/gen"
)

// This is your reusable generator module
Generator: gen.Generator & {

	//
	// user input fields
	//

	// this is the interface for this generator module
	// typically you enforce schema(s) here
	// Data: _
	// Input: #Input

	//
	// Internal Fields
	//

	// This is the global input data the templates will see
	// You can reshape and transform the user inputs
	// While we put it under internal, you can expose In
	// or you can omit In and skip having a global context
	In: {
		// fill as needed
		...
	}

	// Templates and partials are provided via CUE @embed into EmbeddedTemplates/EmbeddedPartials
	EmbeddedTemplates: {}
	EmbeddedPartials: {}
	EmbeddedStatics: {}
	// fill this with file values
	Out: [...gen.#File] & [
	]

	// you can create any intermediate values you need internally

	// open, so your users can build on this
	...
}
`

const cuemodFileTemplate = `
module: "{{ .Module }}/{{ .Name }}"
language: {
	version: "{{ .CueVer }}"
}
deps: {
	"github.com/verdverm/veg/schemas@v0": {
		v: "{{ .VegSchemaVer }}"
	}	
}
`

const finalMsg = `To run the '{{.Name}}' generator...
  $ veg gen        ... or ...
  $ veg gen{{range .Entrypoints}} {{.}}{{ end }} {{ .Name }}.cue -G {{ .Name }}
`

package cmds

import (
	"github.com/verdverm/veg/catalogs/gen/cli/schema"
)

gencmdImport: [{As: "gencmd", Path: "github.com/verdverm/veg/pkg/gen/cmd"}]

GenCommand: schema.Command & {
	// TBD:   "✓"
	Name:    "gen"
	Usage:   "gen [files...]"
	Aliases: ["G"]
	Short:   "CUE powered code generation"
	Long:    GenLongHelp
	Imports: gencmdImport
	Body:    "err = gencmd.Run(args, flags.RootPflags, flags.GenFlags)"

	Flags: [...schema.Flag] & [{
		Name:    "generator"
		Type:    "[]string"
		Default: "nil"
		Help:    "generator tags to run, default is all"
		Long:    "generator"
		Short:   "G"
	}, {
		Name:    "KeepDeleted"
		Type:    "bool"
		Default: "false"
		Help:    "keep files that would be deleted after code generation"
		Long:    "keep-deleted"
	}, {
		Name:    "exec"
		Type:    "bool"
		Default: "false"
		Help:    "enable pre/post-exec support when generating code"
		Long:    "exec"
	}, {
		Name:    "Outdir"
		Type:    "string"
		Default: ""
		Help:    "base directory to write all output u"
		Long:    "outdir"
		Short:   "O"
	}]

	Commands: [{
		Name:    "adhoc"
		Usage:   "adhoc [files...]"
		Short:   "render one-off template and data mappings"
		Long:    AdhocLongHelp
		Imports: gencmdImport
		Body:    "err = gencmd.Adhoc(args, flags.RootPflags, flags.Gen__AdhocFlags)"
		Flags: [{
			Name:    "Template"
			Type:    "[]string"
			Default: "nil"
			Help:    "template mapping to render, see help for format"
			Long:    "template"
			Short:   "T"
		}, {
			Name:    "Partial"
			Type:    "[]string"
			Default: "nil"
			Help:    "file globs to partial templates to register with the templates"
			Long:    "partial"
			Short:   "P"
		}, {
			Name:    "Outdir"
			Type:    "string"
			Default: ""
			Help:    "base directory to write all output"
			Long:    "outdir"
			Short:   "O"
		}, {
			Name:    "AsModule"
			Type:    "string"
			Default: ""
			Help:    "<github.com/username/<name>> like value for the generator module made from the given flags"
			Long:    "as-module"
		}]
	}, {
		Name:    "init"
		Usage:   "init"
		Short:   "initialize a new generator"
		Long:    Short
		Imports: [{As: "gencmd", Path: "github.com/verdverm/veg/pkg/gen/cmd"}, {Path: "github.com/verdverm/veg/cmd/veg/flags"}]
		Body:    "err = gencmd.InitModule(module, flags.RootPflags, flags.GenFlags)"
		Args: [{
			Name:     "module"
			Type:     "string"
			Required: true
			Help:     "module path"
		}]
	}, {
		Name:    "info"
		Usage:   "info"
		Short:   "print details for about generators"
		Long:    Short
		Imports: gencmdImport
		Body:    "err = gencmd.Info(args, flags.RootPflags, flags.GenFlags, flags.Gen__InfoFlags)"
		Flags: [{
			Name:    "Expression"
			Long:    "expr"
			Short:   "e"
			Type:    "[]string"
			Default: "nil"
			Help:    "CUE paths to select outputs, depending on the command"
		}]
	}, {
		Name:    "list"
		Usage:   "list"
		Short:   "print available generators"
		Long:    Short
		Imports: [{As: "gencmd", Path: "github.com/verdverm/veg/pkg/gen/cmd"}, {Path: "github.com/verdverm/veg/cmd/veg/flags"}]
		Body:    "err = gencmd.List(args, flags.RootPflags, flags.GenFlags)"
	}]
}

GenLongHelp: """
	veg unifies CUE with Go's text/template system and diff3
	  build reusable and modular generators
	  edit and regenerate those files while keeping changes

	# Run project generators declared in CUE
	  veg gen
	  veg gen -G Cli

	# Render one-off template mappings with veg gen adhoc
	  veg gen adhoc input.cue -T template.txt

	# Turn adhoc flags into a reusable generator module
	  veg gen adhoc [entrypoints] -T ... --as-module [name]

	# Bootstrap a new generator module
	  veg gen init github.com/verdverm/demos

	# List available generators
	  veg gen list
	"""

AdhocLongHelp: """
	Render one-off template and data mappings without project generator enrichment

	# Render a template
	  veg gen adhoc input.cue -T template.txt
	  veg gen adhoc input.yaml schema.cue -T template.txt

	# Add partials to the template context
	  veg gen adhoc input.cue -T template.txt -P partial.txt

	# Template mapping format: <filepath>:<?cuepath>@<schema>=<?outpath>
	  -T templateA.txt -T templateB.txt
	  -T templateA.txt:foo
	  -T templateB.txt:sub.val@schemas.val
	  -T templateA.txt=a.txt
	  -T templateA.txt:='{{ .name | lower }}.txt'

	# Data files (no template path, format inferred from output extension)
	  -T :sub.val='{{ .name | lower }}.json'

	# Repeated templates use a [] outpath prefix
	  -T template.txt:items='[]out/{{ .filepath }}.txt'
	  -T :items='[]out/{{ .filepath }}.yaml'

	# Output everything to a directory
	  -O out -T types.go -T handlers.go

	# Turn adhoc flags into a reusable generator module
	  veg gen adhoc app.cue -T template.txt --as-module github.com/user/gen
	"""

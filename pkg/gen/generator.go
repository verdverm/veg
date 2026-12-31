package gen

import (
	"fmt"
	"path/filepath"
	"strings"

	"cuelang.org/go/cue"

	"github.com/verdverm/veg/pkg/templates"
	"github.com/verdverm/veg/pkg/veg"
)

const CUE_VENDOR_DIR = "cue.mod/pkg"

// StdoutFilePrefix is the synthetic filepath prefix for adhoc stdout output.
const StdoutFilePrefix = "veg-stdout-"

type TemplateContent struct {
	Content string
	Delims  templates.Delims
}

// A generator pulled from the cue instances
type Generator struct {
	*veg.Node[Generator]
	//
	// Set by Veg via cuelang extraction
	// Label in Cuelang
	Name string

	// Base directory for output
	Outdir string

	// "Global" input, merged with out replacing onto the files
	In  map[string]any
	Val cue.Value

	// Formatting
	FormattingDisabled bool
	FormatData         bool
	FormattingConfigs  map[string]FmtConfig

	// The list fo files for veg to generate, in cue values
	Out []*File

	// Templates, partials, and static files whose contents live in CUE
	EmbeddedTemplates map[string]*TemplateContent
	EmbeddedPartials  map[string]*TemplateContent
	EmbeddedStatics   map[string]string

	// Subgenerators for composition
	Generators map[string]*Generator

	// backpointers, if a subgen
	parent *Generator

	// Use Diff3 & Shadow
	UseDiff3 bool

	// enable pre/post-flows
	ExecFlows bool

	//
	// Veg internal usage
	//

	// Disabled? we do this when looking at expressions and optimizing
	// TODO, make this field available in cuelang?
	Disabled bool

	// Template System Cache
	TemplateMap templates.TemplateMap
	PartialsMap templates.TemplateMap

	// Files and the shadow dir for doing neat things
	OrderedFiles []*File
	Files        map[string]*File
	Shadow       map[string]*File

	// Print extra information
	Debug     bool
	Verbosity int

	// Status for this generator and processing
	Stats *GeneratorStats

	// Cuelang related, also set externally
	CueValue cue.Value
}

func NewGenerator(node *veg.Node[Generator]) *Generator {
	// TODO, only transfer what is needed

	return &Generator{
		Node: node,

		// generator specific vals
		Name:     node.Veg.Label,
		CueValue: node.Value,

		// initialize containers
		PartialsMap: templates.NewTemplateMap(),
		TemplateMap: templates.NewTemplateMap(),
		Generators:  make(map[string]*Generator),
		Files:       make(map[string]*File),
		Shadow:      make(map[string]*File),
		Stats:       &GeneratorStats{},
	}
}

// Returns Generators name path, including parents
// as a path like string
func (G *Generator) NamePath() string {
	p := G.Name
	if G.parent != nil {
		p = filepath.Join(G.parent.NamePath(), p)
	}
	return p
}

// Returns Generators contribution to the output path,
// including parents contributions if a subgen.
// Each gen in the path is [parent]/G.Outdir
func (G *Generator) OutputPath() string {
	p := G.Outdir
	if G.parent != nil {
		p = filepath.Join(G.parent.OutputPath(), p)
	}
	return p
}

// Returns Generators contribution to the shadow path,
// including parents contributions if a subgen.
// Each gen in the path is [parent]/G.Name/G.Outdir
func (G *Generator) ShadowPath() string {
	p := filepath.Join(G.Name, G.Outdir)
	if G.parent != nil {
		p = filepath.Join(G.parent.ShadowPath(), p)
	}
	return p
}

func (G *Generator) Initialize() []error {
	var errs []error
	if G.Verbosity > 1 {
		fmt.Println("initializing:", G.NamePath())
	}

	errs = G.initStaticFiles()
	if len(errs) > 0 {
		return errs
	}

	// First do partials, so available to all templates
	errs = G.initPartials()
	if len(errs) > 0 {
		return errs
	}

	// Then do templates, will be needed for files
	errs = G.initTemplates()
	if len(errs) > 0 {
		return errs
	}

	// Then do files, we should be ready to gen/write now
	errs = G.initFileGens()
	if len(errs) > 0 {
		return errs
	}

	return errs
}

func (G *Generator) initStaticFiles() []error {
	var errs []error
	for p, content := range G.EmbeddedStatics {
		F := &File{
			Filepath:      filepath.Clean(p),
			RenderContent: []byte(content),
			StaticFile:    true,
			parent:        G,
		}

		if _, ok := G.Files[F.Filepath]; ok {
			errs = append(errs, fmt.Errorf("duplicate static file %q in %q", F.Filepath, G.NamePath()))
			continue
		}

		if G.Verbosity > 1 {
			fmt.Printf(" +s %s:%s\n", G.NamePath(), F.Filepath)
		}

		G.Files[F.Filepath] = F
		G.OrderedFiles = append(G.OrderedFiles, F)
	}
	return errs
}

func (G *Generator) initPartials() []error {
	var errs []error
	for path, tc := range G.EmbeddedPartials {
		T, err := templates.CreateFromString(path, tc.Content, tc.Delims)
		if err != nil {
			errs = append(errs, err)
			continue
		}

		if _, ok := G.PartialsMap[path]; !ok {
			if G.Verbosity > 1 {
				fmt.Printf(" +p %s:%s\n", G.NamePath(), path)
			}
			G.PartialsMap[path] = T
		} else {
			errs = append(errs, fmt.Errorf("duplicate partial %s:%s", G.NamePath(), path))
		}
	}

	for _, P := range G.PartialsMap {
		if err := G.registerPartials(P); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

func (G *Generator) initTemplates() []error {
	var errs []error
	for path, tc := range G.EmbeddedTemplates {
		T, err := templates.CreateFromString(path, tc.Content, tc.Delims)
		if err != nil {
			errs = append(errs, err)
			continue
		}

		if _, ok := G.TemplateMap[path]; !ok {
			if G.Verbosity > 1 {
				fmt.Printf(" +t %s:%s\n", G.NamePath(), path)
			}
			G.TemplateMap[path] = T
		} else {
			errs = append(errs, fmt.Errorf("duplicate template %s:%s", G.NamePath(), path))
		}
	}

	for _, T := range G.TemplateMap {
		if err := G.registerPartials(T); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

func (G *Generator) initFileGens() []error {
	var errs []error

	for _, F := range G.Out {
		F.parent = G

		// support text/template in output file path
		if strings.Contains(F.Filepath, "{{") {
			ft, err := templates.CreateFromString("filepath", F.Filepath, templates.Delims{})
			if err != nil {
				errs = append(errs, err)
			}
			bs, err := ft.Render(F.In)
			if err != nil {
				errs = append(errs, err)
			}
			F.Filepath = string(bs)
		}

		F.Filepath = filepath.Clean(F.Filepath)

		if old, ok := G.Files[F.Filepath]; ok {
			static := ""
			if old.StaticFile {
				static = " (static)"
			}

			fmt.Printf("WARN: duplicate generated file %q in %q & %q%s\n", F.Filepath, G.NamePath(), old.parent.NamePath(), static)
			continue
		}

		if G.Verbosity > 1 {
			fmt.Printf(" +f %s:%s\n", G.NamePath(), F.Filepath)
		}

		G.Files[F.Filepath] = F
		G.OrderedFiles = append(G.OrderedFiles, F)
	}

	for _, F := range G.OrderedFiles {
		if err := G.ResolveFile(F); err != nil {
			errs = append(errs, err)
		}
	}

	if len(errs) > 0 {
		ts := make([]string, 0, len(G.TemplateMap))
		for k := range G.TemplateMap {
			ts = append(ts, k)
		}
		errs = append(errs, fmt.Errorf("%s templates: %v", G.NamePath(), ts))
	}

	return errs
}

func (G *Generator) ResolveFile(F *File) error {
	if F.TemplateContent != "" {
		T, err := templates.CreateFromString(F.Filepath, F.TemplateContent, F.TemplateDelims)
		if err != nil {
			return err
		}
		G.registerPartials(T)
		F.TemplateInstance = T
	}

	if F.TemplatePath != "" {
		T, ok := G.TemplateMap[F.TemplatePath]
		if !ok {
			err := fmt.Errorf("Named template %q not found for %s %s", F.TemplatePath, G.Name, F.Filepath)
			F.IsErr = 1
			F.Errors = append(F.Errors, err)
			return err
		}
		F.TemplateInstance = T
	}

	return nil
}

func (G *Generator) registerPartials(T *templates.Template) error {
	if T.T == nil {
		return fmt.Errorf("T template is not initialized %q", T.Name)
	}

	for k, P := range G.PartialsMap {
		t := T.T.New(k)
		if _, err := t.Parse(P.Source); err != nil {
			return err
		}
	}

	return nil
}

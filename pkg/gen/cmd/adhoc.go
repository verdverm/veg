package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"cuelang.org/go/cue"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/cuetils"
	hfmt "github.com/verdverm/veg/pkg/fmt"
	"github.com/verdverm/veg/pkg/gen"
	"github.com/verdverm/veg/pkg/runtime"
	"github.com/verdverm/veg/pkg/templates"
	"github.com/verdverm/veg/pkg/veg"
	"github.com/verdverm/veg/pkg/yagu"
)

// AdhocOptions carries the one-off rendering and scaffolding inputs for adhoc generation.
type AdhocOptions struct {
	Template []string
	Partial  []string
	Outdir   string
	AsModule string
}

// parsed version of the --template flag
// semicolon separated: <filepath>:<?cuepath>@<schema>;[]<?outpath>
type AdhocTemplateConfig struct {
	// Template filepath
	Filepath string

	// TrimPrefix for the template filename when not setting output
	TrimPrefix string

	// CUE path to input value within global value
	Cuepath string

	// CUE path to schema value within global value
	Schema string

	// Filepath to write results, possibly templated
	Outpath string

	// Is this a repeated template
	Repeated bool

	// Is this a data file? What type?
	DataFormat string
}

// Adhoc renders flag-described template/data mappings using Load only.
func Adhoc(args []string, rflags flags.RootPflagpole, aflags flags.Gen__AdhocFlagpole) error {
	if err := hfmt.UpdateFormatterStatus(); err != nil {
		return fmt.Errorf("update formatter status: %w", err)
	}

	rt, err := runtime.New(args, rflags)
	if err != nil {
		return err
	}
	if err := rt.Load(); err != nil {
		cuetils.PrintCueError(err)
		return fmt.Errorf("while loading inputs: %w", err)
	}

	opts := AdhocOptions{
		Template: aflags.Template,
		Partial:  aflags.Partial,
		Outdir:   aflags.Outdir,
		AsModule: aflags.AsModule,
	}
	if len(opts.Template) == 0 {
		return fmt.Errorf("adhoc generation requires at least one -T template mapping")
	}

	if opts.AsModule != "" {
		return adhocAsModule(rt, opts)
	}

	G, err := BuildAdhocGenerator(rt, opts)
	if err != nil {
		return err
	}

	outputBase := rt.OutputDir(opts.Outdir)
	if errs := G.GenerateFiles(outputBase); len(errs) > 0 {
		return fmt.Errorf("adhoc generation: %v", errs)
	}
	if errs := G.Write(outputBase, ""); len(errs) > 0 {
		return fmt.Errorf("adhoc write: %v", errs)
	}
	return nil
}

// BuildAdhocGenerator builds and initializes the synthetic adhoc generator without touching project generators.
func BuildAdhocGenerator(rt *runtime.Runtime, opts AdhocOptions) (*gen.Generator, error) {
	tcfgs := []AdhocTemplateConfig{}
	embeddedTemplates := make(map[string]*gen.TemplateContent)
	embeddedPartials := make(map[string]*gen.TemplateContent)
	add := func(c AdhocTemplateConfig) error {
		if c.Filepath != "" {
			bs, err := os.ReadFile(c.Filepath)
			if err != nil {
				return fmt.Errorf("while reading adhoc template %q: %w", c.Filepath, err)
			}
			embeddedTemplates[c.Filepath] = &gen.TemplateContent{Content: string(bs)}
		}
		tcfgs = append(tcfgs, c)
		return nil
	}

	for _, tf := range opts.Template {
		cfg, err := ParseTemplateFlag(tf)
		if err != nil {
			return nil, err
		}
		if rt.Flags.Verbosity > 1 {
			fmt.Printf("%s -> %#v\n", tf, cfg)
		}

		if strings.Contains(cfg.Filepath, "*") {
			matched, err := yagu.FilepathsFromGlobs([]string{cfg.Filepath})
			if err != nil {
				return nil, err
			}
			for _, file := range matched {
				cfg.Filepath = file
				if err := add(cfg); err != nil {
					return nil, err
				}
			}
		} else if err := add(cfg); err != nil {
			return nil, err
		}
	}

	var h veg.Veg
	h.Label = "AdhocGen"
	h.Path = rt.Value.Path().String()
	h.Gen.Root = true
	h.Gen.Name = "AdhocGen"
	h.Metadata.Name = "AdhocGen"
	node := &veg.Node[gen.Generator]{
		Value: rt.Value,
		Veg:   h,
	}

	G := gen.NewGenerator(node)
	G.Verbosity = rt.Flags.Verbosity
	for _, partial := range opts.Partial {
		bs, err := os.ReadFile(partial)
		if err != nil {
			return nil, fmt.Errorf("while reading adhoc partial %q: %w", partial, err)
		}
		embeddedPartials[partial] = &gen.TemplateContent{Content: string(bs)}
	}
	G.Outdir = ""
	G.UseDiff3 = false
	G.EmbeddedTemplates = embeddedTemplates
	G.EmbeddedPartials = embeddedPartials

	Val := rt.Value
	stdout := 0
	for _, cfg := range tcfgs {
		val := Val
		if cfg.Cuepath != "" {
			p := cue.ParsePath(cfg.Cuepath)
			if p.Err() != nil {
				return nil, fmt.Errorf("while parsing -T flag CUE path %w", p.Err())
			}
			val = val.LookupPath(p)
		}
		if cfg.Schema != "" {
			p := cue.ParsePath(cfg.Schema)
			if p.Err() != nil {
				return nil, fmt.Errorf("while parsing -T flag CUE schema %w", p.Err())
			}
			schema := Val.LookupPath(p)
			val = val.Unify(schema)
		}

		addFile := func(val cue.Value) error {
			var V any
			if err := val.Decode(&V); err != nil {
				return err
			}

			f := &gen.File{FormattingDisabled: false}
			if cfg.DataFormat != "" {
				f.DatafileFormat = cfg.DataFormat
				f.Value = val
			} else {
				f.TemplatePath = cfg.Filepath
				f.In = V
			}

			op := cfg.Outpath
			if op == "" {
				if opts.Outdir != "" {
					op = cfg.Filepath
				} else {
					op = fmt.Sprintf("%s%d", gen.StdoutFilePrefix, stdout)
					stdout++
				}
			}

			ft, err := templates.CreateFromString("outpath", op, templates.Delims{})
			if err != nil {
				return err
			}
			bs, err := ft.Render(V)
			if err != nil {
				return err
			}
			f.Filepath = string(bs)
			if cfg.TrimPrefix != "" {
				f.Filepath = strings.TrimPrefix(f.Filepath, cfg.TrimPrefix)
			}

			G.Out = append(G.Out, f)
			return nil
		}

		if cfg.Repeated {
			if iter, ierr := val.List(); ierr == nil {
				for iter.Next() {
					if err := addFile(iter.Value()); err != nil {
						return nil, err
					}
				}
			} else if iter, ierr := val.Fields(); ierr == nil {
				for iter.Next() {
					if err := addFile(iter.Value()); err != nil {
						return nil, err
					}
				}
			} else {
				return nil, fmt.Errorf("repeated template value is not iterable")
			}
		} else if err := addFile(val); err != nil {
			return nil, err
		}
	}

	if errs := G.Initialize(); len(errs) > 0 {
		return nil, fmt.Errorf("while initializing ad-hoc generator: %v", errs)
	}

	return G, nil
}

// deconstructs the flag into struct
// semicolon separated: <filepath>:<?cuepath>@<schema>=<?outpath>
func ParseTemplateFlag(tf string) (cfg AdhocTemplateConfig, err error) {
	orig := tf

	parts := strings.Split(tf, "=")
	if len(parts) > 1 {
		tf = parts[0]
		cfg.Outpath = parts[1]
	}

	if strings.HasPrefix(cfg.Outpath, "[]") {
		cfg.Outpath = strings.TrimPrefix(cfg.Outpath, "[]")
		cfg.Repeated = true
	}

	parts = strings.Split(tf, "@")
	if len(parts) > 1 {
		tf = parts[0]
		cfg.Schema = parts[1]
	}

	parts = strings.Split(tf, ":")
	if len(parts) > 1 {
		tf = parts[0]
		cfg.Cuepath = parts[1]
		if cfg.Cuepath == "." {
			cfg.Cuepath = ""
		}
	}

	if tf == "" {
		if cfg.Outpath == "" {
			return cfg, fmt.Errorf("error parsing -T flag, expected output file for data file in %q", orig)
		}
		cfg.DataFormat = filepath.Ext(cfg.Outpath)[1:]
	} else {
		parts = strings.Split(tf, "+")
		if len(parts) > 1 {
			cfg.TrimPrefix = parts[0]
			tf = parts[0] + parts[1]
		}
		cfg.Filepath = tf
	}

	return cfg, nil
}

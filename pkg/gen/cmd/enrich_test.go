package cmd

import (
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/enrich"
	"github.com/verdverm/veg/pkg/gen"
	"github.com/verdverm/veg/pkg/runtime"
	"github.com/verdverm/veg/pkg/veg"
)

func compileGenRoot(t *testing.T, src string) (cue.Value, *veg.Node[any]) {
	t.Helper()
	val := cuecontext.New().CompileString(src)
	if val.Err() != nil {
		t.Fatalf("compile CUE: %v", val.Err())
	}
	v := veg.Veg{Path: "G", Label: "G"}
	v.Gen.Root = true
	v.Metadata.Name = "test-gen"
	return val, &veg.Node[any]{Value: val.LookupPath(cue.ParsePath("G")), Veg: v}
}

const baseGenCUE = `
G: {
	Debug: false, Val: {}, ModuleName: ""
	EmbeddedTemplates: {}, EmbeddedPartials: {}, EmbeddedStatics: {}
	Name:       "test-gen"
	Outdir:     "out"
	In:         name: string | *"default"
	Val:        {}
	Diff3:      bool | *true
	Out:        []
	Templates:  []
	Partials:   []
	Statics:    []
	Generators: {}
}
`

func TestApplyGeneratorFlagsDiff3(t *testing.T) {
	root, node := compileGenRoot(t, baseGenCUE)
	nodes := []*veg.Node[any]{node}

	gens, err := enrich.DecodeGenerators(enrich.Generators(nodes, ""), root, enrich.GenOptions{Diff3FlagSet: false})
	if err != nil {
		t.Fatalf("DecodeGenerators: %v", err)
	}
	if !gens[0].UseDiff3 {
		t.Fatal("expected schema-default Diff3 to decode as UseDiff3=true")
	}

	R := NewGenRuntime(&runtime.Runtime{}, flags.GenFlagpole{NoFormat: true})
	R.Generators = gens
	R.ApplyGeneratorFlags()
	if !gens[0].UseDiff3 {
		t.Fatal("expected UseDiff3 to remain true without explicit flag override")
	}
	if !gens[0].NoFormat {
		t.Fatal("expected NoFormat to be applied")
	}

	R.Diff3FlagSet = true
	R.GenFlags.Diff3 = false
	R.ApplyGeneratorFlags()
	if gens[0].UseDiff3 || !gens[0].Diff3FlagSet {
		t.Fatalf("expected explicit Diff3FlagSet override to set UseDiff3=false, got %v", gens[0].UseDiff3)
	}

	rootFalse, nodeFalse := compileGenRoot(t, "G: {Name: \"test-gen\", Outdir: \"out\", In: {}, Val: {}, Diff3: false, Out: [], Templates: [], Partials: [], Statics: [], Generators: {}, Debug: false, ModuleName: \"\", EmbeddedTemplates: {}, EmbeddedPartials: {}, EmbeddedStatics: {}}")
	gensFalse, err := enrich.DecodeGenerators(enrich.Generators([]*veg.Node[any]{nodeFalse}, ""), rootFalse, enrich.GenOptions{})
	if err != nil {
		t.Fatalf("DecodeGenerators false: %v", err)
	}
	if gensFalse[0].UseDiff3 {
		t.Fatal("expected CUE Diff3: false to decode UseDiff3=false")
	}
}

func TestFilledInAndPostFilter(t *testing.T) {
	root, node := compileGenRoot(t, baseGenCUE)
	filled := root.FillPath(cue.ParsePath("G.In.name"), cuecontext.New().CompileString(`"filled"`))
	gens, err := enrich.DecodeGenerators(enrich.Generators([]*veg.Node[any]{node}, ""), filled, enrich.GenOptions{})
	if err != nil {
		t.Fatalf("DecodeGenerators: %v", err)
	}
	if got := gens[0].In["name"]; got != "filled" {
		t.Fatalf("expected fresh G.In name=filled, got %v", got)
	}

	R := NewGenRuntime(&runtime.Runtime{}, flags.GenFlagpole{Generator: []string{"other-"}})
	R.Generators = []*gen.Generator{gens[0]}
	R.SelectGenerators()
	if len(R.Generators) != 0 {
		t.Fatalf("expected -G other- to filter out test-gen, got %d", len(R.Generators))
	}

	R.GenFlags.Generator = []string{"test-*"}
	R.Generators = []*gen.Generator{gens[0]}
	R.SelectGenerators()
	if len(R.Generators) != 1 {
		t.Fatalf("expected -G test-* to keep test-gen, got %d", len(R.Generators))
	}
}

package create

import (
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/enrich"
	"github.com/verdverm/veg/pkg/veg"
)

func TestCreateInputFillsDecodedGeneratorIn(t *testing.T) {
	val := cuecontext.New().CompileString(`
Gen: {
	Name: "creator"
	Debug: false, Val: {}, ModuleName: ""
	EmbeddedTemplates: {}, EmbeddedPartials: {}, EmbeddedStatics: {}
	Diff3: bool | *true
	Create: {
		Input: {name: string}
		Message: Before: "creating"
	}
	In: name: Create.Input.name
	Outdir: "out"
	Out: []
	Templates: []
	Partials: []
	Statics: []
	Generators: {}
}`)
	if val.Err() != nil {
		t.Fatalf("compile CUE: %v", val.Err())
	}
	v := veg.Veg{Path: "Gen", Label: "Gen"}
	v.Gen.Root = true
	v.Metadata.Name = "creator"
	n := &veg.Node[any]{Value: val.LookupPath(cue.ParsePath("Gen")), Veg: v}
	gens := enrich.Generators([]*veg.Node[any]{n}, "")
	G := gens[0]
	G.CueValue = val.LookupPath(cue.ParsePath("Gen"))

	if err := handleGeneratorCreate(G, flags.RootPflagpole{}, flags.CreateFlagpole{}, nil, map[string]any{"name": "from-input"}); err != nil {
		t.Fatalf("handleGeneratorCreate: %v", err)
	}
	root := val.FillPath(cue.ParsePath("Gen"), G.CueValue)
	decoded, err := enrich.DecodeGenerators(gens, root, enrich.GenOptions{})
	if err != nil {
		t.Fatalf("DecodeGenerators: %v", err)
	}
	if got := decoded[0].In["name"]; got != "from-input" {
		t.Fatalf("expected G.In name from create input, got %v", got)
	}
}

func TestLooksLikeRepo(t *testing.T) {
	type tcase struct {
		str string
		exp bool
	}
	cases := []tcase{
		{exp: false, str: "./"},
		{exp: false, str: "../"},
		{exp: false, str: "../../.."},
		{exp: false, str: "../../../foo"},
		{exp: false, str: "foo"},
		{exp: false, str: "foo.cue"},
		{exp: false, str: "foo/bar"},
		{exp: false, str: "foo/bar.cue"},
		{exp: false, str: "foo/bar/baz.cue"},
		{exp: true, str: "github.com/verdverm/vegmod-cli"},
		{exp: true, str: "github.com/verdverm/vegmod-cli/creator"},
		{exp: true, str: "veg.io/hofmod-cli"},
	}

	for _, C := range cases {
		if r := looksLikeRepo(C.str); r != C.exp {
			t.Fatalf("for %q, expected %v but got %v", C.str, C.exp, r)
		}
	}
}

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/load"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/runtime"
)

func TestAdhocModuleScaffoldsEmbeddedInputs(t *testing.T) {
	t.Skip("this is hanging or something, likely becausee it relies on real services (not a normal test)")
	dir := t.TempDir()
	inputs := filepath.Join(dir, "inputs")
	if err := os.MkdirAll(inputs, 0755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"input.cue":  "package inputs\nitems: [{name: \"one\"}]\n",
		"item.txt":   "{{ template \"shared\" . }}\n",
		"shared.txt": "{{ define \"shared\" }}{{ .name }}{{ end }}",
	} {
		if err := os.WriteFile(filepath.Join(inputs, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(cwd); err != nil {
			t.Error(err)
		}
	})

	rt, err := runtime.New([]string{filepath.Join(inputs, "input.cue")}, flags.RootPflagpole{})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Load(); err != nil {
		t.Fatal(err)
	}
	err = adhocAsModule(rt, AdhocOptions{
		Template: []string{filepath.Join(inputs, "item.txt") + ":items=[]out/{{ .name }}.txt"},
		Partial:  []string{filepath.Join(inputs, "shared.txt")},
		AsModule: "example.com/scaffold",
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"gen/gen.cue", "gen/embed.cue", "templates/item.txt", "partials/shared.txt"} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("scaffold %s: %v", path, err)
		}
	}
	bs, err := os.ReadFile("gen/gen.cue")
	if err != nil {
		t.Fatal(err)
	}
	src := string(bs)
	for _, want := range []string{
		`"templates/item.txt": {Content: _templates["templates/item.txt"]}`,
		`"partials/shared.txt": {Content: _partials["partials/shared.txt"]}`,
		`TemplatePath: "templates/item.txt"`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("gen/gen.cue missing %q", want)
		}
	}

	ctx := cuecontext.New()
	instances := load.Instances([]string{"./gen"}, &load.Config{Dir: dir})
	if len(instances) != 1 {
		t.Fatalf("got %d build instances", len(instances))
	}
	value := ctx.BuildInstance(instances[0])
	if err := value.Err(); err != nil {
		t.Fatal(err)
	}
	templates := value.LookupPath(cue.ParsePath("Generator.EmbeddedTemplates"))
	if !templates.LookupPath(cue.ParsePath(`"templates/item.txt"`)).Exists() {
		t.Error("embedded template does not resolve")
	}
	partials := value.LookupPath(cue.ParsePath("Generator.EmbeddedPartials"))
	if !partials.LookupPath(cue.ParsePath(`"partials/shared.txt"`)).Exists() {
		t.Error("embedded partial does not resolve")
	}
}

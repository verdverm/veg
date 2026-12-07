package core

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCoreDoesNotImportDomainPackages(t *testing.T) {
	for _, dir := range []string{".", "../components"} {
		paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, spec := range file.Imports {
				path, _ := strconv.Unquote(spec.Path.Value)
				if strings.HasPrefix(path, "github.com/verdverm/veg/") &&
					!strings.HasPrefix(path, "github.com/verdverm/veg/pkg/tui/") {
					t.Errorf("%s imports domain package %s", path, spec.Path.Value)
				}
			}
		}
	}
}

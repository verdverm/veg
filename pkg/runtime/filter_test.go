package runtime

import (
	"testing"

	"github.com/verdverm/veg/pkg/veg"
)

func TestKeepPattern(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		want     bool
	}{
		{"anything", nil, true},
		{"anything", []string{}, true},
		{"Cli", []string{"Cli"}, true},
		{"Cli", []string{"cl"}, false},
		{"CliExtra", []string{"Cli"}, true},
		{"cli", []string{"cli*"}, true},
		{"cli,veg", []string{"cli,veg"}, true},
		{"other", []string{"cli*"}, false},
		// slash-wrapped patterns keep their slashes when passed to regexp
		{"Cli", []string{"/Cli/"}, false},
		{"/Cli/", []string{"/Cli/"}, true},
		{"/a/b", []string{"/a"}, true},
		{"b", []string{"/b/"}, false},
		// invalid regexp inside slashes prints and rejects rather than matching
		{"/[a/", []string{"/[a/"}, false},
		{"Cli", []string{"other", "Cl"}, true},
		{"Cli", []string{"other"}, false},
	}
	for _, tc := range tests {
		if got := KeepPattern(tc.name, tc.patterns); got != tc.want {
			t.Errorf("KeepPattern(%q, %v) = %v, want %v", tc.name, tc.patterns, got, tc.want)
		}
	}
}

func TestFilterNames(t *testing.T) {
	items := []*veg.Node[any]{{}, {}}
	items[0].Veg.Metadata.Name = "Alpha"
	items[1].Veg.Metadata.Name = "Beta"
	items = append(items, &veg.Node[any]{})
	items[2].Veg.Metadata.Name = "Alpine"
	got := FilterNames(items, []string{"Al"})
	if len(got) != 2 || got[0].VegName() != "Alpha" || got[1].VegName() != "Alpine" {
		t.Fatalf("FilterNames = %v, want [Alpha Alpine]", got)
	}
	if all := FilterNames(items, nil); len(all) != 3 {
		t.Fatalf("FilterNames with nil patterns = %v, want all items", all)
	}
}

package runtime

import (
	"testing"

	"cuelang.org/go/cue/cuecontext"
	"github.com/verdverm/veg/pkg/agent"
	"github.com/verdverm/veg/pkg/veg"
)

func TestExtractMeta(t *testing.T) {
	val := cuecontext.New().CompileString(`{}`)
	node := veg.New[any]("agent", val, nil, nil)
	node.Veg.Agentic.Kind = "agent"
	n := &agent.Agentic{Node: node}
	n.Veg.Agentic.Name = ""
	n.Veg.Metadata.Name = "meta-name"
	name, kind, mname := extractMeta(n)
	if name != "meta-name" || kind != "agent" || mname != "meta-name" {
		t.Fatalf("extractMeta = %q %q %q", name, kind, mname)
	}
	n.Veg.Agentic.Name = "explicit"
	name, _, _ = extractMeta(n)
	if name != "explicit" {
		t.Fatalf("agentic name should win, got %q", name)
	}
}

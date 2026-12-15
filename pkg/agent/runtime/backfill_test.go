package runtime

import (
	"strings"
	"testing"

	"cuelang.org/go/cue/cuecontext"

	"github.com/verdverm/veg/pkg/agent"
	agentconfig "github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/veg"
)

func agenticNode(kind, source string) *agent.Agentic {
	val := cuecontext.New().CompileString(source)
	node := veg.New[any](kind, val, nil, nil)
	node.Veg.Agentic.Kind = kind
	return &agent.Agentic{Node: node}
}

// Retired node kinds used to be separate files before they moved under
// policy.cue. Dropping them silently would turn an existing deny list into
// an allow-all, so they must fail loudly.
func TestDecodeAgenticsRejectsRetiredKinds(t *testing.T) {
	for _, kind := range []string{"limits", "guidance", "permissions"} {
		t.Run(kind, func(t *testing.T) {
			cfg := agentconfig.NewConfig()
			err := decodeAgentics(cfg, []*agent.Agentic{agenticNode(kind, "{}")})
			if err == nil {
				t.Fatalf("retired kind %q was silently accepted", kind)
			}
			if !strings.Contains(err.Error(), "policy") {
				t.Fatalf("error does not point at policy.cue: %v", err)
			}
		})
	}
}

func TestDecodeAgenticsRejectsUnknownKind(t *testing.T) {
	cfg := agentconfig.NewConfig()
	if err := decodeAgentics(cfg, []*agent.Agentic{agenticNode("polcy", "{}")}); err == nil {
		t.Fatal("typo'd kind was silently dropped")
	}
}

// presets are a real @agentic kind (.veg/presets.cue). They must decode and
// must not trip the unknown-kind guard, which previously left the whole config
// empty and broke session.create and agent lookup.
func TestDecodeAgenticsDecodesPreset(t *testing.T) {
	cfg := agentconfig.NewConfig()
	n := agenticNode("preset", `{agent: "coding", model: "qwen-flash", env: "agent", dir: "."}`)
	n.Veg.Agentic.Name = "default"
	if err := decodeAgentics(cfg, []*agent.Agentic{n}); err != nil {
		t.Fatalf("preset kind rejected: %v", err)
	}
	p, ok := cfg.Presets["default"]
	if !ok {
		t.Fatalf("preset not stored: %+v", cfg.Presets)
	}
	if p.Agent != "coding" || p.Model != "qwen-flash" || p.Env != "agent" || p.Dir != "." {
		t.Fatalf("preset not decoded: %+v", p)
	}
}

func TestDecodeAgenticsDecodesPolicy(t *testing.T) {
	cfg := agentconfig.NewConfig()
	src := `{limits: {tools: {maxBatchSize: 1}}}`
	if err := decodeAgentics(cfg, []*agent.Agentic{agenticNode("policy", src)}); err != nil {
		t.Fatal(err)
	}
	if cfg.Policy.Limits.Tools.Limits.MaxBatchSize == nil || *cfg.Policy.Limits.Tools.Limits.MaxBatchSize != 1 {
		t.Fatalf("policy not decoded: %+v", cfg.Policy.Limits.Tools.Limits)
	}
}

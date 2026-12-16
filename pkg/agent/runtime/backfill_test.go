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

// Every other @agentic kind must land in its map, keyed by the name the node
// carries; a silent drop here means a configured tool, model or environ
// disappears from the runtime without an error.
func TestDecodeAgenticsDecodesNamedKinds(t *testing.T) {
	cfg := agentconfig.NewConfig()
	nodes := []*agent.Agentic{
		agenticNode("agent", `{name: "coding", model: "m"}`),
		agenticNode("provider", `{provider: "openai"}`),
		agenticNode("model", `{name: "m", id: "m"}`),
		agenticNode("tool", `{name: "exec"}`),
		agenticNode("environ", `{name: "agent"}`),
		agenticNode("defaults", `{agent: "coding"}`),
		agenticNode("tokenizer", `{provider: "local"}`),
	}
	if err := decodeAgentics(cfg, nodes); err != nil {
		t.Fatal(err)
	}
	if cfg.Agents["coding"].Model != "m" {
		t.Fatalf("agent not decoded: %+v", cfg.Agents)
	}
	if _, ok := cfg.Providers["openai"]; !ok {
		t.Fatalf("provider not decoded: %+v", cfg.Providers)
	}
	if cfg.Models["m"].Id != "m" {
		t.Fatalf("model not decoded: %+v", cfg.Models)
	}
	if _, ok := cfg.Tools["exec"]; !ok {
		t.Fatalf("tool not decoded: %+v", cfg.Tools)
	}
	if _, ok := cfg.Environs["agent"]; !ok {
		t.Fatalf("environ not decoded: %+v", cfg.Environs)
	}
	if cfg.Defaults.Agent != "coding" {
		t.Fatalf("defaults not decoded: %+v", cfg.Defaults)
	}
	if cfg.Tokenizer.Provider != "local" {
		t.Fatalf("tokenizer not decoded: %+v", cfg.Tokenizer)
	}
}

// A named node without an in-value name falls back to the #veg metadata name.
func TestDecodeAgenticsNameFallback(t *testing.T) {
	cfg := agentconfig.NewConfig()
	for _, kind := range []string{"agent", "provider", "model", "tool", "environ", "preset"} {
		n := agenticNode(kind, `{}`)
		n.Veg.Agentic.Name = "from-meta-" + kind
		if err := decodeAgentics(cfg, []*agent.Agentic{n}); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	for _, name := range []string{"from-meta-agent", "from-meta-model", "from-meta-tool", "from-meta-environ", "from-meta-preset"} {
		found := false
		for _, m := range []map[string]bool{
			keysOf(cfg.Agents), keysOf(cfg.Models), keysOf(cfg.Tools), keysOf(cfg.Environs), keysOf(cfg.Presets),
		} {
			found = found || m[name]
		}
		if !found {
			t.Fatalf("%q not stored anywhere", name)
		}
	}
}

func keysOf[V any](m map[string]V) map[string]bool {
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}

// Embed nodes register their templates; a bad template is an error.
func TestDecodeAgenticsEmbeds(t *testing.T) {
	cfg := agentconfig.NewConfig()
	n := agenticNode("embed", `{"prompt.md": "hello {{.agent.Name}}"}`)
	if err := decodeAgentics(cfg, []*agent.Agentic{n}); err != nil {
		t.Fatal(err)
	}
	if cfg.Templates["prompt.md"] == nil {
		t.Fatalf("embed template not stored: %+v", cfg.Templates)
	}
	bad := agenticNode("embed", `{"bad.md": "{{broken"}`)
	if err := decodeAgentics(agentconfig.NewConfig(), []*agent.Agentic{bad}); err == nil {
		t.Fatal("broken embed template was accepted")
	}
}

func TestExtractMeta(t *testing.T) {
	n := agenticNode("agent", `{}`)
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

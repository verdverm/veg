package runtime

import (
	"testing"

	"github.com/verdverm/veg/pkg/agent"
	agentconfig "github.com/verdverm/veg/pkg/agent/config"
)

// An embed node whose value is not a path->content struct must be an error.
// decodeAgentics only handles the StructKind case, so any other shape is
// silently dropped and the agent's prompt templates go missing with no
// diagnostic.
func TestDecodeAgenticsEmbedRejectsNonStruct(t *testing.T) {
	for _, src := range []string{`"just a string"`, `["a", "b"]`, `42`} {
		t.Run(src, func(t *testing.T) {
			cfg := agentconfig.NewConfig()
			err := decodeAgentics(cfg, []*agent.Agentic{agenticNode("embed", src)})
			if err == nil {
				t.Fatalf("embed value %s was silently accepted (templates: %v)", src, cfg.Templates)
			}
		})
	}
}

// Two policy nodes must not silently let the last one win: a duplicated
// @agentic(policy) in the project is a config error, not an override.
func TestDecodeAgenticsRejectsDuplicatePolicy(t *testing.T) {
	cfg := agentconfig.NewConfig()
	nodes := []*agent.Agentic{
		agenticNode("policy", `{limits: {tools: {maxBatchSize: 1}}}`),
		agenticNode("policy", `{limits: {tools: {maxBatchSize: 9}}}`),
	}
	if err := decodeAgentics(cfg, nodes); err == nil {
		t.Fatalf("duplicate policy nodes were accepted; last wins with %v", *cfg.Policy.Limits.Tools.Limits.MaxBatchSize)
	}
}

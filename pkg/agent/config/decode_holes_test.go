package config_test

import (
	"testing"

	"github.com/verdverm/veg/pkg/agent"
	agentconfig "github.com/verdverm/veg/pkg/agent/config"
)

// An embed node whose value is not a path->content struct must be an error.
// DecodeAgentics only handles the StructKind case, so any other shape is
// silently dropped and the agent's prompt templates go missing with no
// diagnostic.
func TestDecodeAgenticsEmbedRejectsNonStruct(t *testing.T) {
	for _, src := range []string{`"just a string"`, `["a", "b"]`, `42`} {
		t.Run(src, func(t *testing.T) {
			cfg := agentconfig.NewConfig()
			err := agentconfig.DecodeAgentics(cfg, []*agent.Agentic{agenticNode("embed", src)})
			if err == nil {
				t.Fatalf("embed value %s was silently accepted (templates: %v)", src, cfg.Templates)
			}
		})
	}
}

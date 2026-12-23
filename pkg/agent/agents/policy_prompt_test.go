package agents

import (
	"os"
	"strings"
	"testing"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/templates"
)

func TestPolicyFragmentRendersResolvedPolicy(t *testing.T) {
	b, err := os.ReadFile("../../../.veg/embed/shared/policy.md")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.NewConfig()
	cfg.Policy = config.Policy{
		Limits: config.Limits{Turn: config.TurnLimits{MaxSteps: intPtr(42)}},
		Permissions: config.Permissions{
			"exec": {Features: config.ExecFeatures{AllowPipelines: true}},
			"fs_*": {Patterns: []config.PermissionPattern{{Pattern: "docs/**", Effect: config.PermissionAllow}}},
		},
	}
	tpl, err := templates.CreateFromString("shared/policy.md", string(b), templates.Delims{})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Templates["shared/policy.md"] = tpl
	agt := config.Agent{Name: "coding", PromptFiles: []string{"shared/policy.md"}}

	out, err := RenderSystemPrompt(cfg, agt, config.Environ{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "maxSteps=42") || !strings.Contains(out, "maxToolCalls=10") {
		t.Fatalf("resolved limits missing:\n%s", out)
	}
	if !strings.Contains(out, "`docs/**` -\u003e allow") {
		t.Fatalf("permissions missing:\n%s", out)
	}
	if !strings.Contains(out, "allowPipelines=true") || !strings.Contains(out, "allowHeredocs=false") || !strings.Contains(out, "enforceFSPermissions=true") {
		t.Fatalf("exec features missing:\n%s", out)
	}
}

func intPtr(v int) *int { return &v }

package agents

import (
	"context"
	"iter"
	"strings"
	"testing"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/policy"
	"github.com/verdverm/veg/pkg/templates"
)

// stubLLM is the smallest model.LLM that satisfies the interface; these tests
// build agents but never run a model call.
type stubLLM struct{ name string }

func (s stubLLM) Name() string                     { return s.name }
func (s stubLLM) Capabilities() model.Capabilities { return model.Capabilities{} }
func (s stubLLM) GenerateContent(context.Context, *model.LLMRequest, bool) iter.Seq2[*model.LLMResponse, error] {
	return func(func(*model.LLMResponse, error) bool) {}
}

// cueTestConfig builds a config with one agent, the builtin tools it may use,
// a model and an environ, all in memory.
func cueTestConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg := config.NewConfig()
	cfg.Agents["coding"] = config.Agent{
		Name:        "coding",
		Model:       "test-model",
		Description: "a test agent",
		PromptFiles: []string{"prompt.md"},
		Tools:       []string{"fs_read", "fs_list", "fs_glob", "fs_grep", "fs_edit", "fs_write", "fs_del", "exec"},
		Environ:     "agent",
	}
	for _, name := range []string{"fs_read", "fs_list", "fs_glob", "fs_grep", "fs_edit", "fs_write", "fs_del", "exec"} {
		cfg.Tools[name] = config.Tool{Name: name, Description: "test " + name}
	}
	cfg.Models["test-model"] = config.Model{Name: "test-model", Id: "test-model", Provider: "openai"}
	cfg.Environs["agent"] = config.Environ{Name: "agent", Prompt: "container docs"}
	prompt, err := templates.CreateFromString("prompt.md", "You are {{.agent.Name}} in {{.env.Name}}.", templates.Delims{})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Templates["prompt.md"] = prompt
	return cfg
}

func cueTestModels() map[string]model.LLM {
	return map[string]model.LLM{"test-model": stubLLM{name: "test-model"}}
}

func TestLoadAgentMergesAgentsMD(t *testing.T) {
	cfg := cueTestConfig(t)
	cfg.AgentsMD = map[string]string{"AGENTS.md": "global", "only-global.md": "g"}
	agt := cfg.Agents["coding"]
	agt.AgentsMD = map[string]string{"AGENTS.md": "agent", "agent.md": "a"}
	cfg.Agents["coding"] = agt

	got, err := LoadAgent(cfg, "coding")
	if err != nil {
		t.Fatal(err)
	}
	if got.AgentsMD["AGENTS.md"] != "agent" {
		t.Fatalf("agent-owned markdown did not win: %v", got.AgentsMD)
	}
	if got.AgentsMD["only-global.md"] != "g" || got.AgentsMD["agent.md"] != "a" {
		t.Fatalf("merged markdown missing entries: %v", got.AgentsMD)
	}
	if _, err := LoadAgent(cfg, "nope"); err == nil {
		t.Fatal("missing agent was accepted")
	}
}

func TestRawPromptSourceOrderAndErrors(t *testing.T) {
	cfg := cueTestConfig(t)
	agt, err := LoadAgent(cfg, "coding")
	if err != nil {
		t.Fatal(err)
	}
	agt.Project = projectFiles(map[string]string{
		"b/AGENTS.md": "nested",
		"AGENTS.md":   "root",
	})
	src, err := rawPromptSource(cfg, agt)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(src, "You are {{.agent.Name}}") {
		t.Fatalf("prompt file not included: %q", src)
	}
	if !strings.Contains(src, "root") || strings.Contains(src, "nested") {
		t.Fatalf("only root project files belong in the prompt source: %q", src)
	}

	agt.PromptFiles = []string{"missing.md"}
	if _, err := rawPromptSource(cfg, agt); err == nil {
		t.Fatal("missing prompt file was accepted")
	}
}

func TestRenderSystemPrompt(t *testing.T) {
	cfg := cueTestConfig(t)
	agt, err := LoadAgent(cfg, "coding")
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := RenderSystemPrompt(cfg, agt, cfg.Environs["agent"])
	if err != nil {
		t.Fatal(err)
	}
	if prompt != "You are coding in agent." {
		t.Fatalf("rendered prompt = %q", prompt)
	}

	// The selected environ is exposed to the template as .env.
	envPrompt, err := templates.CreateFromString("env.md", "env: {{.env.Name}} {{.env.Prompt}}", templates.Delims{})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Templates["env.md"] = envPrompt
	agt.PromptFiles = []string{"env.md"}
	prompt, err = RenderSystemPrompt(cfg, agt, cfg.Environs["agent"])
	if err != nil {
		t.Fatal(err)
	}
	if prompt != "env: agent container docs" {
		t.Fatalf("environ not exposed to template: %q", prompt)
	}
	agt.PromptFiles = []string{"prompt.md"}
	cfg.Templates["prompt.md"].Source = "{{broken"
	if _, err := RenderSystemPrompt(cfg, agt, cfg.Environs["agent"]); err == nil {
		t.Fatal("broken template was accepted")
	}
}

func TestRenderInstructionsWithNameAndState(t *testing.T) {
	cfg := cueTestConfig(t)
	agt, err := LoadAgent(cfg, "coding")
	if err != nil {
		t.Fatal(err)
	}
	// The instructions path passes .env as a map of state keys, not the
	// environ, so it uses a template that only names the agent.
	plain, err := templates.CreateFromString("plain.md", "You are {{.agent.Name}}.", templates.Delims{})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Templates["plain.md"] = plain
	agt.PromptFiles = []string{"plain.md"}
	out, err := RenderInstructionsWithNameAndState(cfg, agt, "coding", map[string]any{"basedir": "/work", "other": 1}, map[string]string{"AGENTS.md": "env root", "docs/AGENTS.md": "env nested"})
	if err != nil {
		t.Fatal(err)
	}
	if out != "You are coding." {
		t.Fatalf("rendered instructions = %q", out)
	}

	// A template that reports CONTEXT SIZE: is rendered twice, the second
	// time with the size filled in.
	sized, err := templates.CreateFromString("sized.md", "CONTEXT SIZE: {{.contextSize}} {{.agent.Name}}", templates.Delims{})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Templates["sized.md"] = sized
	agt.PromptFiles = []string{"sized.md"}
	out, err = RenderInstructionsWithNameAndState(cfg, agt, "coding", map[string]any{"basedir": "/work"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The first pass renders the missing key as <no value>, which is 31 bytes;
	// the second pass sees that length as .contextSize.
	if out != "CONTEXT SIZE: 31 coding" {
		t.Fatalf("context size not rendered on the second pass: %q", out)
	}

	provider := RenderInstructions(cfg, agt, nil)
	if provider == nil {
		t.Fatal("nil instruction provider")
	}
}

func TestPrepareDataWithNameAndState(t *testing.T) {
	cfg := cueTestConfig(t)
	agt := cfg.Agents["coding"]
	agt.AgentsMD = map[string]string{"AGENTS.md": "agt root", "sub/AGENTS.md": "agt nested"}
	data, err := PrepareDataWithNameAndState(cfg, agt, "coding", map[string]any{"basedir": "/work"}, map[string]string{"AGENTS.md": "env root"})
	if err != nil {
		t.Fatal(err)
	}
	mds, ok := data["agentsMd"].([]config.AgentMD)
	if !ok || len(mds) != 1 {
		t.Fatalf("agentsMd = %#v", data["agentsMd"])
	}
	for _, md := range mds {
		if strings.Contains(md.Path, "/") {
			t.Fatalf("nested file leaked into agentsMd: %v", mds)
		}
	}
	all, ok := data["allAgentsMd"].([]config.AgentMD)
	if !ok || len(all) != 2 {
		t.Fatalf("allAgentsMd = %#v", data["allAgentsMd"])
	}
	if keys, ok := data["stateKeys"].([]string); !ok || len(keys) != 1 || keys[0] != "basedir" {
		t.Fatalf("stateKeys = %#v", data["stateKeys"])
	}
	if data["agent"].(config.Agent).Name != "coding" || data["config"].(*config.Config) != cfg {
		t.Fatal("agent/config data wrong")
	}
}

func TestBuildAgentUsesModelAndTools(t *testing.T) {
	cfg := cueTestConfig(t)
	built, err := BuildAgent(cfg, "coding", "default", cueTestModels(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if built.Name() != "coding" {
		t.Fatalf("agent name = %q", built.Name())
	}

	if _, err := BuildAgent(cfg, "coding", "unknown-model", cueTestModels(), nil); err == nil {
		t.Fatal("unknown model was accepted")
	}
}

func TestBuildAgentWithSystemPromptSkipsInstructions(t *testing.T) {
	cfg := cueTestConfig(t)
	built, err := BuildAgentWithSystemPrompt(cfg, "coding", "test-model", cueTestModels(), map[string]string{"AGENTS.md": "root"}, "captured prompt", nil)
	if err != nil {
		t.Fatal(err)
	}
	if built.Name() != "coding" {
		t.Fatalf("agent name = %q", built.Name())
	}
	if _, err := BuildAgentWithSystemPrompt(cfg, "missing", "test-model", cueTestModels(), nil, "p", nil); err == nil {
		t.Fatal("missing agent was accepted")
	}
}

func TestBuildToolsErrors(t *testing.T) {
	cfg := cueTestConfig(t)
	pol, err := policy.Compile(config.Policy{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	agt := cfg.Agents["coding"]
	agt.Tools = []string{"not-a-tool"}
	if _, err := buildTools(cfg, agt, cueTestModels(), nil, nil, pol); err == nil {
		t.Fatal("unknown tool was accepted")
	}

	// An @name entry is a sub-agent tool.
	cfg.Agents["helper"] = config.Agent{Name: "helper", Model: "test-model"}
	agt.Tools = []string{"@helper"}
	ts, err := buildTools(cfg, agt, cueTestModels(), nil, nil, pol)
	if err != nil {
		t.Fatal(err)
	}
	if len(ts) != 1 || ts[0].Name() != "helper" {
		t.Fatalf("agent tool = %v", ts)
	}

	agt.Tools = []string{"@missing"}
	if _, err := buildTools(cfg, agt, cueTestModels(), nil, nil, pol); err == nil {
		t.Fatal("unknown agent tool was accepted")
	}
}

func TestBuildMcpRejectsUnknownToolset(t *testing.T) {
	cfg := cueTestConfig(t)
	agt := cfg.Agents["coding"]
	agt.Mcp = []string{"nope"}
	if _, err := buildMcp(cfg, agt, cueTestModels()); err == nil {
		t.Fatal("unknown mcp toolset was accepted")
	}
}

func TestBuildAgentSubAgents(t *testing.T) {
	cfg := cueTestConfig(t)
	cfg.Agents["helper"] = config.Agent{Name: "helper", Model: "test-model"}
	agt := cfg.Agents["coding"]
	agt.SubAgents = []string{"@helper"}
	cfg.Agents["coding"] = agt

	if _, err := BuildAgent(cfg, "coding", "test-model", cueTestModels(), nil); err != nil {
		t.Fatal(err)
	}

	agt.SubAgents = []string{"plain-name"}
	cfg.Agents["coding"] = agt
	if _, err := BuildAgent(cfg, "coding", "test-model", cueTestModels(), nil); err == nil {
		t.Fatal("subagent without @ prefix was accepted")
	}

	agt.SubAgents = []string{"@missing"}
	cfg.Agents["coding"] = agt
	if _, err := BuildAgent(cfg, "coding", "test-model", cueTestModels(), nil); err == nil {
		t.Fatal("missing subagent was accepted")
	}
}

func TestAddCallbacksBeforeAgentStopsOnSessionLimit(t *testing.T) {
	maxTurns := 1
	pol, err := policy.Compile(config.Policy{Limits: config.Limits{
		Session: config.SessionLimits{MaxTurns: &maxTurns},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sess := &Session{Sid: "s", CanonicalSession: &usageTestSession{usage: policy.Usage{
		Session: policy.ScopeUsage{Turns: 5},
	}}}
	c := &llmagent.Config{}
	addCallbacks(&config.Config{}, config.Agent{}, nil, sess, pol, c)
	ctx := &contextTestAgentContext{ContextMock: &agent.ContextMock{}}
	content, err := c.BeforeAgentCallbacks[0](ctx)
	if err != nil {
		t.Fatal(err)
	}
	if content == nil || len(content.Parts) == 0 {
		t.Fatal("session limit did not produce a stop notice")
	}

	// A nil session means zero usage, so the callback allows the turn.
	c2 := &llmagent.Config{}
	addCallbacks(&config.Config{}, config.Agent{}, nil, nil, pol, c2)
	if content, err := c2.BeforeAgentCallbacks[0](ctx); err != nil || content != nil {
		t.Fatalf("unexpected stop for empty usage: %v %v", content, err)
	}
}

func TestAddCallbacksAfterModelAndAfterAgent(t *testing.T) {
	pol, err := policy.Compile(config.Policy{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &llmagent.Config{}
	addCallbacks(&config.Config{}, config.Agent{}, nil, nil, pol, c)
	ctx := &contextTestAgentContext{ContextMock: &agent.ContextMock{}}

	if resp, err := c.OnModelErrorCallbacks[0](ctx, &model.LLMRequest{}, nil); err != nil || resp != nil {
		t.Fatalf("on model error = %v %v", resp, err)
	}
	if content, err := c.AfterAgentCallbacks[0](ctx); err != nil || content != nil {
		t.Fatalf("after agent = %v %v", content, err)
	}
	resp := &model.LLMResponse{Content: genai.NewContentFromText("ok", genai.RoleModel)}
	got, err := c.AfterModelCallbacks[0](ctx, resp, nil)
	if err != nil || got != resp {
		t.Fatalf("after model rewrote an allowed response: %v %v", got, err)
	}
	if _, err := c.AfterModelCallbacks[0](ctx, resp, context.Canceled); err == nil {
		t.Fatal("after model swallowed an error")
	}
}

// usageTestSession is a session handle that reports a fixed usage snapshot, so
// callbacks reading accounting through UsageReader can be exercised.
type usageTestSession struct {
	contextTestSessionImpl
	usage policy.Usage
}

func (u *usageTestSession) Usage() policy.Usage { return u.usage }

var _ = session.State(nil)

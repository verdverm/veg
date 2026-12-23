package agents

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"

	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/load"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/agenttool"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/policy"
	"github.com/verdverm/veg/pkg/agent/tools/exec"
	"github.com/verdverm/veg/pkg/agent/tools/filesys"
	"github.com/verdverm/veg/pkg/agent/tools/mcp"
	"github.com/verdverm/veg/pkg/templates"
)

func LoadAgent(cfg *config.Config, agentName string) (config.Agent, error) {
	agt, ok := cfg.Agents[agentName]
	if !ok {
		return config.Agent{}, fmt.Errorf("agent not found: %q", agentName)
	}

	// Merge agent-owned Markdown with global defaults, with agent entries winning.
	mds := make(map[string]string)
	maps.Copy(mds, cfg.AgentsMD)
	maps.Copy(mds, agt.AgentsMD)
	agt.AgentsMD = mds

	return agt, nil
}

// this needs to be supported through a hierarchy of unification
// dir, project, user, org... with modules and per-request
// (hence the CUE, still todo for more CUEism in memory ^^)

// just cause this file is open... random thought
//
// 1. I have left stuff like this all over the code, should build a specialized agent for this
// 2. Why not build an agent (team) that can...
//   1. search a dir or repo for them (3.1 i.e.), summarize
//   2. do some deep research
//   3. build a plan to tackle them, output something structured
//   4. update roadmap / kanban
// 3. sub-team / agent
//   1. process one file at a time
//   2. store comment and context
//   3. give back to 2.1
//
// So then, can we build an agent that can assemble different setups like this, depending on the task?

// this code constructs one or more agents from a CUE value
// to build up an agentic system
func OldAgenticCUE(agentDir string, models map[string]model.LLM) (cfg *config.Config, err error) {
	// loadup and validate our agentic CUE
	if strings.HasPrefix(agentDir, ".veg") {
		agentDir = "./" + agentDir
	}
	// fmt.Println("AgenticCUE", agentDir)
	ctx := cuecontext.New()
	entrypoints := []string{agentDir}
	bis := load.Instances(entrypoints, &load.Config{
		Package: "veg",
	})
	bi := bis[0]
	if bi.Err != nil {
		return cfg, fmt.Errorf("while loading agentic CUE: %w", bi.Err)
	}
	val := ctx.BuildInstance(bi)
	if val.Err() != nil {
		return cfg, fmt.Errorf("while building agentic CUE: %w", val.Err())
	}

	// if err := val.Validate(); err != nil {
	// 	return config, fmt.Errorf("while validating agentic CUE: %w", err)
	// }

	// fmt.Println("AgenticCUE.value:", val, "\n\n")

	// decode the agentic CUE into a struct
	cfg = new(config.Config)
	err = val.Decode(cfg)
	if err != nil {
		return cfg, fmt.Errorf("while decoding agentic CUE: %w", err)
	}

	// err = prepareTemplates(cfg)
	// if err != nil {
	// 	return cfg, fmt.Errorf("while preparing templates: %w", err)
	// }

	if cfg.AgentsMD == nil {
		cfg.AgentsMD = make(map[string]string)
	}

	// fmt.Println("AgenticCUE.config:", config)
	return cfg, nil
}

func BuildAgent(
	cfg *config.Config,
	agentName string,
	modelName string,
	models map[string]model.LLM,
	environMDs map[string]string,
) (agent.Agent, error) {
	agt, err := LoadAgent(cfg, agentName)
	if err != nil {
		return nil, err
	}
	agt.Project = projectFiles(environMDs)
	env := cfg.Environs[agt.Environ]
	if env.Name == "" {
		env.Name = agt.Environ
	}
	prompt, err := RenderSystemPrompt(cfg, agt, env)
	if err != nil {
		return nil, err
	}
	return buildAgentWithPrompt(cfg, agt, modelName, models, environMDs, prompt, nil)
}

// BuildAgentWithSystemPrompt constructs an agent with the prompt captured at
// session initialization instead of rendering instructions during model calls.
func BuildAgentWithSystemPrompt(
	cfg *config.Config,
	agentName string,
	modelName string,
	models map[string]model.LLM,
	environMDs map[string]string,
	systemPrompt string,
	sess *Session,
) (agent.Agent, error) {
	agt, err := LoadAgent(cfg, agentName)
	if err != nil {
		return nil, err
	}
	if environMDs != nil {
		agt.Project = projectFiles(environMDs)
	}
	return buildAgentWithPrompt(cfg, agt, modelName, models, environMDs, systemPrompt, sess)
}

func buildAgentWithPrompt(
	cfg *config.Config,
	agt config.Agent,
	modelName string,
	models map[string]model.LLM,
	environMDs map[string]string,
	systemPrompt string,
	sess *Session,
) (agent.Agent, error) {
	if modelName == "" || modelName == "default" {
		modelName = agt.Model
	}
	mdl, ok := models[modelName]
	if !ok {
		return nil, fmt.Errorf("unknown model %q in agent %q", modelName, agt.Name)
	}

	prompt := systemPrompt
	pol, err := policy.Compile(config.ResolvePolicy(cfg.Policy, agt.Policy), policy.Tokenizer())
	if err != nil {
		return nil, fmt.Errorf("while compiling policy for %q: %w", agt.Name, err)
	}
	c := llmagent.Config{
		Name:        agt.Name,
		Model:       mdl,
		Description: agt.Description,
		GenerateContentConfig: &genai.GenerateContentConfig{
			ThinkingConfig: &genai.ThinkingConfig{IncludeThoughts: true},
		},
		InstructionProvider: func(agent.ReadonlyContext) (string, error) {
			return prompt, nil
		},
	}

	ts, err := buildTools(cfg, agt, models, environMDs, sess, pol)
	if err != nil {
		return nil, fmt.Errorf("while building tools for %q: %w", agt.Name, err)
	}
	c.Tools = ts

	mcp, err := buildMcp(cfg, agt, models)
	if err != nil {
		return nil, fmt.Errorf("while building mcp toolsets for %q: %w", agt.Name, err)
	}
	c.Toolsets = append(c.Toolsets, mcp...)

	addCallbacks(cfg, agt, environMDs, sess, pol, &c)
	for _, sa := range agt.SubAgents {
		if subagent, found := strings.CutPrefix(sa, "@"); found {
			A, aerr := BuildAgent(cfg, subagent, "default", models, environMDs)
			if aerr != nil {
				return nil, fmt.Errorf("error creating agent subagent %q in agent %q", subagent, agt.Name)
			}
			c.SubAgents = append(c.SubAgents, A)
		} else {
			return nil, fmt.Errorf("unknown subagent %q in agent %q", sa, agt.Name)
		}
	}

	return llmagent.New(c)
}

func buildMcp(cfg *config.Config, agt config.Agent, models map[string]model.LLM) ([]tool.Toolset, error) {
	var ts []tool.Toolset
	for _, name := range agt.Mcp {
		var (
			t   tool.Toolset
			err error
		)
		switch name {
		case "github":
			t, err = mcp.GithubMCPToolset(context.Background())
		case "tavily":
			t, err = mcp.TavilyMCPToolset(context.Background())
		case "quickbooks":
			t, err = mcp.QuickbooksMCPToolset(context.Background())
		default:
			err = fmt.Errorf("unknown mcp toolset")
		}
		if err != nil {
			return nil, fmt.Errorf("while initializing %s mcp toolset: %w", name, err)
		}
		ts = append(ts, t)
	}
	return ts, nil
}

func buildTools(cfg *config.Config, agt config.Agent, models map[string]model.LLM, environMDs map[string]string, sess *Session, pol *policy.Policy) ([]tool.Tool, error) {
	var ts []tool.Tool
	for _, t := range agt.Tools {
		// fmt.Printf("%s.tool: %q\n", agt.Name, t)
		var T tool.Tool
		var err error

		// @<agent> handling
		agentAsTool, found := strings.CutPrefix(t, "@")
		// fmt.Printf("%s.tool.agent: %q ? %v\n", agt.Name, agentAsTool, found)
		if found {
			A, aerr := BuildAgent(cfg, agentAsTool, "default", models, environMDs)
			if aerr != nil {
				return nil, fmt.Errorf("error creating agent tool %q in agent %q: %w", t, agt.Name, aerr)
			}
			T = agenttool.New(A, &agenttool.Config{
				SkipSummarization: true,
			})
			ts = append(ts, T)
			continue
		}

		// otherwise a builtin tool
		tcfg, ok := cfg.Tools[t]
		if !ok {
			return nil, fmt.Errorf("unknown tool %q in agent %q", t, agt.Name)
		}
		switch t {

		// fs query
		case "fs_read":
			T, err = filesys.FilesysRead(tcfg.Name, tcfg.Description, pol, func() policy.Usage { return sessionUsage(sess) })
		case "fs_list":
			T, err = filesys.FilesysList(tcfg.Name, tcfg.Description, pol, func() policy.Usage { return sessionUsage(sess) })
		case "fs_glob":
			T, err = filesys.FilesysGlob(tcfg.Name, tcfg.Description, pol, func() policy.Usage { return sessionUsage(sess) })
		case "fs_grep":
			T, err = filesys.FilesysGrep(tcfg.Name, tcfg.Description, pol, func() policy.Usage { return sessionUsage(sess) })

		// fs mutate
		case "fs_edit":
			T, err = filesys.FilesysEdit(tcfg.Name, tcfg.Description, pol, func() policy.Usage { return sessionUsage(sess) })
		case "fs_write":
			T, err = filesys.FilesysWrite(tcfg.Name, tcfg.Description, pol, func() policy.Usage { return sessionUsage(sess) })
		case "fs_del":
			T, err = filesys.FilesysDel(tcfg.Name, tcfg.Description, pol, func() policy.Usage { return sessionUsage(sess) })

		// doThings
		case "exec":
			T, err = exec.Exec(tcfg.Name, tcfg.Description, pol, func() policy.Usage { return sessionUsage(sess) }, func(callID string, index, _ int, status string) {
				if sess != nil {
					sess.Emit(Activity{Stage: StageExec, CallID: callID, Index: index, Status: status})
				}
			})
		// browser
		// search like
		// veg/flow

		default:
			return nil, fmt.Errorf("unknown tool %q in agent %q %q %v", t, agt.Name, agentAsTool, found)
		}
		if err != nil {
			return nil, fmt.Errorf("while creating tool %s: %w", t, err)
		}

		// keep the tool
		ts = append(ts, T)
	}

	// fmt.Println("Final Tools:", ts)
	return ts, nil
}

func addCallbacks(cfg *config.Config, agt config.Agent, environMDs map[string]string, sess *Session, pol *policy.Policy, c *llmagent.Config) {
	// Excess tool calls from a Trim verdict stay FunctionCalls in the model
	// event and are refused here in BeforeTool, so ADK emits normal
	// FunctionResponse events and never mixes calls and responses in one event.
	var refusedMx sync.Mutex
	refusedCalls := make(map[string]policy.Verdict)
	c.OnModelErrorCallbacks = []llmagent.OnModelErrorCallback{
		func(ctx agent.Context, llmRequest *model.LLMRequest, llmResponseError error) (*model.LLMResponse, error) {
			// if llmResponseError != nil {
			// 	fmt.Printf("ModelError.%s: %s\n", ctx.AgentName(), llmResponseError)
			// }
			return nil, nil
		},
	}

	c.BeforeAgentCallbacks = []agent.BeforeAgentCallback{
		func(ctx agent.Context) (*genai.Content, error) {
			verdict := pol.CheckSession(sessionUsage(sess))
			if verdict.Kind != policy.Allow {
				return genai.NewContentFromText(verdict.Notice, genai.RoleModel), nil
			}
			return nil, nil
		},
	}

	c.BeforeModelCallbacks = []llmagent.BeforeModelCallback{
		func(ctx agent.Context, req *model.LLMRequest) (*model.LLMResponse, error) {
			// fmt.Printf("\nBMC.%s\n", ctx.AgentName())

			if err := injectProjectContext(ctx, pol, agt, sess, req); err != nil {
				return nil, err
			}

			// print system prompt before sending to LLM

			// hmmm, little utils like this could get spread throughout the code
			// TODO, make a schema somewhere for the various config (cli, system, per-user, per-session, state)
			// showStr, err := ctx.State().Get("showSystemPrompt")
			// fmt.Println("showSystemPrompt.1?", showStr, err)
			// if showStr != nil {
			// 	show, err := strconv.ParseBool(showStr.(string))
			// 	fmt.Println("showSystemPrompt.2?", show, err)
			// 	if err == nil && show {
			// 		fmt.Println(req.Config.SystemInstruction.Parts[0].Text)
			// 	}
			// }

			return nil, nil
		},
	}

	c.BeforeToolCallbacks = []llmagent.BeforeToolCallback{
		func(ctx agent.Context, t tool.Tool, args map[string]any) (map[string]any, error) {
			callID := ctx.FunctionCallID()
			refusedMx.Lock()
			refusal, isRefused := refusedCalls[callID]
			if isRefused {
				delete(refusedCalls, callID)
			}
			refusedMx.Unlock()
			if isRefused {
				return verdictResult(refusal), nil
			}
			verdict, plan := pol.CheckToolCall(t.Name(), args, sessionUsage(sess))
			if verdict.Kind != policy.Allow {
				return verdictResult(verdict), nil
			}
			// A filtered batch is applied here, at the hook that owns the effect:
			// denied elements never run and are merged back into the result by
			// the AfterTool hook below.
			// When every element was filtered out there is nothing left to run,
			// so the refusal result is returned from here instead of letting
			// the tool execute an empty batch.
			if plan != nil && len(plan.Kept) == 0 && len(plan.Denied) > 0 {
				result := map[string]any{}
				policy.ApplyBatchPlan(t.Name(), args, result, plan)
				return result, nil
			}
			policy.ApplyBatchPlan(t.Name(), args, nil, plan)
			return nil, nil
		},
	}

	//
	// reverse order on the way out
	//

	c.AfterToolCallbacks = []llmagent.AfterToolCallback{
		func(ctx agent.Context, t tool.Tool, args, result map[string]any, err error) (map[string]any, error) {
			if err != nil {
				var ve *policy.VerdictError
				if errors.As(err, &ve) {
					return verdictResult(ve.Verdict), nil
				}
				return nil, err
			}
			// Restore filtered elements and their original indices.
			pol.MergeFilteredResults(t.Name(), args, result)
			// Bounding the result is the last chance to keep oversized output out
			// of the context. Each item is checked on its own text, where line
			// structure exists; nothing is shortened means nothing changes.
			if trimmed := trimToolResult(ctx, pol, t.Name(), result); trimmed != nil {
				return trimmed, nil
			}
			return nil, nil
		},
	}

	c.AfterModelCallbacks = []llmagent.AfterModelCallback{
		func(ctx agent.Context, res *model.LLMResponse, err error) (*model.LLMResponse, error) {
			if err != nil {
				return nil, err
			}
			verdict := pol.CheckModelResponse(res, sessionUsage(sess))
			if verdict.Kind == policy.Stop {
				return terminalResponse(verdict.Notice), nil
			}
			// Bound each response part before it becomes history.
			if trimmed := trimResponseParts(ctx, pol, res); trimmed != nil {
				res = trimmed
			}
			// Mark excess tool calls to be refused in BeforeTool, leaving the
			// model call event untouched so every call pairs with a tool event.
			if verdict.Kind == policy.Trim {
				out, excess := refuseExcessCalls(res, verdict)
				refusedMx.Lock()
				for id, v := range excess {
					refusedCalls[id] = v
				}
				refusedMx.Unlock()
				return out, nil
			}
			return res, nil
		},
	}

	c.AfterAgentCallbacks = []agent.AfterAgentCallback{
		func(ctx agent.Context) (*genai.Content, error) {
			// fmt.Printf("\nAAC.%s\n", ctx.AgentName())
			return nil, nil
		},
	}
}

func RenderInstructions(cfg *config.Config, agt config.Agent, environMDs map[string]string) llmagent.InstructionProvider {
	return func(ctx agent.ReadonlyContext) (string, error) {
		return RenderInstructionsWithNameAndState(cfg, agt, ctx.AgentName(), maps.Collect(ctx.ReadonlyState().All()), environMDs)
	}
}

func RenderInstructionsWithNameAndState(cfg *config.Config, agt config.Agent, name string, state map[string]any, environMDs map[string]string) (string, error) {
	// TODO, this last arg is annoying, should have two funcs
	// fmt.Println("RenderInstructions.Agent", agt.Name)

	source, err := rawPromptSource(cfg, agt)
	if err != nil {
		return "", err
	}

	// Retain the legacy stateful rendering path for existing callers.
	t, err := templates.CreateFromString(agt.Name, source, templates.Delims{})
	if err != nil {
		fmt.Println("ERROR.RenderInstructions.Create", err)
		return "", err
	}
	t.Name = agt.Name + "-inline"
	for _, T := range cfg.Templates {
		registered := t.T.New(T.Name)
		_, err := registered.Parse(T.Source)
		if err != nil {
			return "", fmt.Errorf("while cross registering templates (%s,%s): %w", t.Name, T.Name, err)
		}
	}

	// gather data
	data, err := PrepareDataWithNameAndState(cfg, agt, name, state, environMDs)
	if err != nil {
		fmt.Println("ERROR.RenderInstructions.Prepare", err)
		return "", err
	}

	// debugPrintData(data)

	// render instruction (first time) to get length
	b, err := t.Render(data)
	if err != nil {
		fmt.Println("ERROR.RenderInstructions.Render.First", err)
		return "", err
	}

	if strings.Contains(string(b), "CONTEXT SIZE:") {
		// TODO, calculate tokens instead?
		data["contextSize"] = len(b)

		b, err = t.Render(data)
		if err != nil {
			fmt.Println("ERROR.RenderInstructions.Render.Final", err)
			return "", err
		}
	}

	s := string(b)

	// TODO, add conditional logging from Agent config
	// fmt.Printf("RenderInstructions.Final %s\n%s\n", agt.Name, s)

	return s, nil
}

type KVPair struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

func prepareData(cfg *config.Config, agt config.Agent, environMDs map[string]string) func(ctx agent.ReadonlyContext) (map[string]any, error) {
	return func(ctx agent.ReadonlyContext) (map[string]any, error) {
		return PrepareDataWithNameAndState(cfg, agt, ctx.AgentName(), maps.Collect(ctx.ReadonlyState().All()), environMDs)
	}
}

func PrepareDataWithNameAndState(cfg *config.Config, agt config.Agent, agentName string, state map[string]any, environMDs map[string]string) (map[string]any, error) {
	data := make(map[string]any)

	// environment of the workspace / vscode
	// TODO, this should be included with the expanded environ context (just environMDs for now)
	data["env"] = map[string]any{
		"basedir": state["basedir"],
	}
	data["config"] = cfg
	data["agent"] = agt
	data["policy"] = config.ResolvePolicy(cfg.Policy, agt.Policy)

	agtmd := make(map[string]string)
	// root agent files, debatable if always needed
	for agtPath, agtContent := range agt.AgentsMD {
		if !strings.Contains(agtPath, "/") {
			agtmd[agtPath] = agtContent
		}
	}
	// root project files, always included
	for envPath, envContent := range environMDs {
		if !strings.Contains(envPath, "/") {
			agtmd[envPath] = envContent
		}
	}

	// fmt.Println("USING INSTRUCTION FILES:", slices.Collect(maps.Keys(agtmd)))

	agtmdSorted := make([]config.AgentMD, 0, len(agtmd))
	for p, c := range agtmd {
		agtmdSorted = append(agtmdSorted, config.AgentMD{Path: p, Content: c})
	}
	sort.Slice(agtmdSorted, func(i, j int) bool {
		p1 := agtmdSorted[i].Path
		p2 := agtmdSorted[j].Path

		parts1 := strings.Split(p1, "/")
		parts2 := strings.Split(p2, "/")

		if len(parts1) != len(parts2) {
			return len(parts1) < len(parts2)
		}

		return p1 < p2
	})

	data["agentsMd"] = agtmdSorted

	// All Agent MDs (requested for full list visibility)
	// Merge both agt.AgentsMD and environMDs
	allMDs := make(map[string]string)
	maps.Copy(allMDs, agt.AgentsMD)
	maps.Copy(allMDs, environMDs)

	allAgtmdSorted := make([]config.AgentMD, 0, len(allMDs))
	for p, c := range allMDs {
		allAgtmdSorted = append(allAgtmdSorted, config.AgentMD{Path: p, Content: c})
	}
	sort.Slice(allAgtmdSorted, func(i, j int) bool {
		return allAgtmdSorted[i].Path < allAgtmdSorted[j].Path
	})
	data["allAgentsMd"] = allAgtmdSorted

	stateKeys := slices.Collect(maps.Keys(state))
	slices.Sort(stateKeys)
	data["stateKeys"] = stateKeys

	return data, nil
}

func debugPrintData(data map[string]any) {
	fmt.Println("stateKeys:")
	if keys, ok := data["stateKeys"].([]string); ok {
		for _, k := range keys {
			fmt.Println(" ", k)
		}
	}

	fmt.Println("cacheKeys:")
	if cache, ok := data["cache"].([]KVPair); ok {
		for _, kv := range cache {
			fmt.Println(" ", kv.Key)
		}
	}

	fmt.Println("filesKeys:")
	if files, ok := data["files"].([]KVPair); ok {
		for _, kv := range files {
			fmt.Println(" ", kv.Key)
		}
	}

	fmt.Println("agentKeys:")
	if agtmd, ok := data["agentsMd"].([]config.AgentMD); ok {
		for _, am := range agtmd {
			fmt.Println(" ", am.Path)
		}
	}

	fmt.Println("dataKeys:")
	dataKeys := slices.Collect(maps.Keys(data))
	slices.Sort(dataKeys)
	for _, k := range dataKeys {
		fmt.Println(" ", k)
	}

	fmt.Println("subconscious:", data["subconscious"])
}
